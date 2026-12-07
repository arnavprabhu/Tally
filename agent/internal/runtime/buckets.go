package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/state"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

const keySep = "\x1f"

// BucketKey identifies one hourly usage bucket (device is implicit).
type BucketKey struct {
	Provider   string
	AccountKey string
	Model      string
	Project    string
	Hour       time.Time // UTC, truncated to the hour
	Source     string
}

// String encodes the key for the persisted ledger.
func (k BucketKey) String() string {
	return strings.Join([]string{k.Provider, k.AccountKey, k.Model, k.Project, k.Hour.UTC().Format(time.RFC3339), k.Source}, keySep)
}

// ParseBucketKey reverses String.
func ParseBucketKey(s string) (BucketKey, bool) {
	p := strings.Split(s, keySep)
	if len(p) != 6 {
		return BucketKey{}, false
	}
	h, err := time.Parse(time.RFC3339, p[4])
	if err != nil {
		return BucketKey{}, false
	}
	return BucketKey{Provider: p[0], AccountKey: p[1], Model: p[2], Project: p[3], Hour: h.UTC(), Source: p[5]}, true
}

// NormalizeEvent fills defaults; returns false if the event should be dropped.
//
// authoritative is true when the event comes from a Result with Replace set: its
// billing/provider-API buckets are absolute totals, so an all-zero bucket is a real
// correction (e.g. a refund taking a $10 hour to $0) and must survive to Merge.
func NormalizeEvent(e *core.UsageEvent, providerID string, minTime, maxTime time.Time, authoritative bool) bool {
	if e.Provider == "" {
		e.Provider = providerID
	}
	if e.Source == "" {
		e.Source = core.SourceLocalLog
	}
	if e.Time.IsZero() || e.Time.Before(minTime) || e.Time.After(maxTime) {
		return false
	}
	e.Model = strings.TrimSpace(e.Model)
	if e.Model == "" {
		e.Model = "unknown"
	}
	e.Project = core.ProjectName(e.Project) // defensive: basename only, never a path
	if e.Tokens.Total() == 0 && e.Requests == 0 && e.CostUSD == 0 {
		return authoritative && IsVendorSource(e.Source)
	}
	if e.CostUSD == 0 && e.Source != core.SourceBillingAPI && e.Tokens.Total() > 0 {
		e.CostUSD = pricing.CostAt(e.Provider, e.Model, e.Time, e.Tokens)
	}
	return true
}

// IsVendorSource reports whether a source describes vendor-reported (account-wide)
// totals rather than locally logged calls.
func IsVendorSource(s string) bool {
	return s == core.SourceBillingAPI || s == core.SourceProviderAPI
}

// Dedupe keeps one event per non-empty DedupeKey (the one with the most tokens; ties →
// first seen). Events without a key are all kept. Order is preserved.
func Dedupe(events []core.UsageEvent) []core.UsageEvent {
	idx := map[string]int{}
	out := events[:0:0]
	for _, e := range events {
		if e.DedupeKey == "" {
			out = append(out, e)
			continue
		}
		if i, ok := idx[e.DedupeKey]; ok {
			if e.Tokens.Total() > out[i].Tokens.Total() {
				out[i] = e
			}
			continue
		}
		idx[e.DedupeKey] = len(out)
		out = append(out, e)
	}
	return out
}

// Bucketize sums events into UTC hour buckets.
func Bucketize(events []core.UsageEvent) map[BucketKey]*state.Totals {
	out := map[BucketKey]*state.Totals{}
	for _, e := range events {
		k := BucketKey{
			Provider: e.Provider, AccountKey: e.AccountKey, Model: e.Model, Project: e.Project,
			Hour: e.Time.UTC().Truncate(time.Hour), Source: e.Source,
		}
		t := out[k]
		if t == nil {
			t = &state.Totals{}
			out[k] = t
		}
		t.Input += e.Tokens.Input
		t.Output += e.Tokens.Output
		t.CacheRead += e.Tokens.CacheRead
		t.CacheWrite += e.Tokens.CacheWrite
		t.Reasoning += e.Tokens.Reasoning
		reqs := int64(e.Requests)
		t.Requests += reqs
		t.CostUSD += e.CostUSD
	}
	return out
}

func maxTotals(a, b state.Totals) state.Totals {
	return state.Totals{
		Input: max(a.Input, b.Input), Output: max(a.Output, b.Output),
		CacheRead: max(a.CacheRead, b.CacheRead), CacheWrite: max(a.CacheWrite, b.CacheWrite),
		Reasoning: max(a.Reasoning, b.Reasoning), Requests: max(a.Requests, b.Requests),
		CostUSD: math.Max(a.CostUSD, b.CostUSD),
	}
}

// Row builds the wire row for a bucket.
func Row(k BucketKey, t state.Totals) upload.UsageRow {
	return upload.UsageRow{
		Provider: k.Provider, AccountKey: k.AccountKey, Model: k.Model, Project: k.Project,
		Hour: k.Hour.UTC().Format(time.RFC3339), Source: k.Source,
		InputTokens: t.Input, OutputTokens: t.Output, CacheReadTokens: t.CacheRead,
		CacheWriteTokens: t.CacheWrite, ReasoningTokens: t.Reasoning, Requests: t.Requests,
		CostUSD: math.Round(t.CostUSD*1e6) / 1e6,
	}
}

// RowHash is a stable hash of a wire row.
func RowHash(r upload.UsageRow) string {
	b, _ := json.Marshal(r)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:12])
}

// Merge folds freshly computed buckets into the ledger and returns how many records
// changed. replace=true (authoritative vendor totals) overwrites; otherwise each
// field takes max(previous, new) so partial collections (timeouts, truncated API
// windows, rotated logs) never shrink a bucket that was already reported.
func Merge(ledger *state.Buckets, fresh map[BucketKey]*state.Totals, replace bool) int {
	changed := 0
	for k, t := range fresh {
		ks := k.String()
		rec := ledger.Items[ks]
		if rec == nil && *t == (state.Totals{}) {
			// A zero correction only matters for a bucket we already reported.
			continue
		}
		nt := *t
		if rec != nil && !replace {
			nt = maxTotals(rec.Totals, nt)
		}
		h := RowHash(Row(k, nt))
		if rec == nil {
			rec = &state.BucketRecord{Hour: k.Hour}
			ledger.Items[ks] = rec
		}
		if rec.Hash != h {
			changed++
		}
		rec.Totals, rec.Hash = nt, h
	}
	return changed
}

// Pending returns the ledger rows not yet accepted by the server, sorted by hour, with
// the ledger keys in the same order.
func Pending(ledger *state.Buckets, filter func(BucketKey) bool) ([]upload.UsageRow, []string) {
	type item struct {
		k  BucketKey
		ks string
		t  state.Totals
	}
	var items []item
	for ks, r := range ledger.Items {
		if r.Hash == r.UploadedHash {
			continue
		}
		k, ok := ParseBucketKey(ks)
		if !ok {
			continue
		}
		if filter != nil && !filter(k) {
			continue
		}
		items = append(items, item{k, ks, r.Totals})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].k.Hour.Equal(items[j].k.Hour) {
			return items[i].k.Hour.Before(items[j].k.Hour)
		}
		return items[i].ks < items[j].ks
	})
	rows := make([]upload.UsageRow, len(items))
	keys := make([]string, len(items))
	for i, it := range items {
		rows[i] = Row(it.k, it.t)
		keys[i] = it.ks
	}
	return rows, keys
}

// MergeAccounts dedupes accounts by (provider, account_key); later non-empty fields win.
func MergeAccounts(in []core.Account) []core.Account {
	idx := map[string]int{}
	var out []core.Account
	for _, a := range in {
		k := a.Provider + keySep + a.AccountKey
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, a)
			continue
		}
		cur := &out[i]
		if a.Label != "" {
			cur.Label = a.Label
		}
		if a.PlanName != "" {
			cur.PlanName = a.PlanName
		}
		if a.BillingMode != "" && a.BillingMode != core.BillingUnknown {
			cur.BillingMode = a.BillingMode
		}
		if a.PlanMonthlyUSD != nil {
			cur.PlanMonthlyUSD = a.PlanMonthlyUSD
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].AccountKey < out[j].AccountKey
	})
	return out
}

// MergeLimits dedupes limits by (provider, account_key, window); last wins.
func MergeLimits(in []core.Limit) []core.Limit {
	idx := map[string]int{}
	var out []core.Limit
	for _, l := range in {
		k := l.Provider + keySep + l.AccountKey + keySep + l.Window
		if i, ok := idx[k]; ok {
			out[i] = l
			continue
		}
		idx[k] = len(out)
		out = append(out, l)
	}
	return out
}
