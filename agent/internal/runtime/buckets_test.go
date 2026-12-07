package runtime

import (
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

var t0 = time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)

func ev(model string, at time.Time, in, out int64, key string) core.UsageEvent {
	return core.UsageEvent{Provider: "claude", AccountKey: "acct", Model: model, Project: "Tally", Time: at,
		Source: core.SourceLocalLog, Tokens: core.Tokens{Input: in, Output: out}, Requests: 1, CostUSD: 0.01, DedupeKey: key}
}

func TestBucketize(t *testing.T) {
	evs := []core.UsageEvent{
		ev("m1", t0.Add(5*time.Minute), 10, 1, ""),
		ev("m1", t0.Add(59*time.Minute), 20, 2, ""),
		ev("m1", t0.Add(60*time.Minute), 40, 4, ""), // next hour
		ev("m2", t0.Add(10*time.Minute), 1, 1, ""),  // other model
	}
	evs[3].Project = "Other"
	b := Bucketize(evs)
	if len(b) != 3 {
		t.Fatalf("buckets %d", len(b))
	}
	k := BucketKey{Provider: "claude", AccountKey: "acct", Model: "m1", Project: "Tally", Hour: t0, Source: core.SourceLocalLog}
	got := b[k]
	if got == nil || got.Input != 30 || got.Output != 3 || got.Requests != 2 || got.CostUSD < 0.0199 {
		t.Fatalf("hour bucket %+v", got)
	}
	// Non-UTC times land in the right UTC hour.
	loc := time.FixedZone("CDT", -5*3600)
	b2 := Bucketize([]core.UsageEvent{ev("m1", t0.In(loc).Add(30*time.Minute), 1, 0, "")})
	for k := range b2 {
		if !k.Hour.Equal(t0) || k.Hour.Location() != time.UTC {
			t.Fatalf("hour %v", k.Hour)
		}
	}
}

func TestBucketKeyRoundtrip(t *testing.T) {
	k := BucketKey{Provider: "codex", AccountKey: "", Model: "gpt-5", Project: "", Hour: t0, Source: core.SourceProviderAPI}
	k2, ok := ParseBucketKey(k.String())
	if !ok || k2 != k {
		t.Fatalf("roundtrip %+v vs %+v", k2, k)
	}
}

func TestDedupe(t *testing.T) {
	evs := []core.UsageEvent{
		ev("m", t0, 10, 5, "msg1:req1"),
		ev("m", t0, 10, 50, "msg1:req1"), // streaming update with more output → kept
		ev("m", t0, 10, 5, "msg1:req1"),
		ev("m", t0, 1, 1, ""),
		ev("m", t0, 1, 1, ""),
		ev("m", t0, 7, 7, "msg2:req2"),
	}
	out := Dedupe(evs)
	if len(out) != 4 {
		t.Fatalf("len %d", len(out))
	}
	if out[0].Tokens.Output != 50 {
		t.Fatalf("kept wrong duplicate: %+v", out[0].Tokens)
	}
}

func TestNormalizeEvent(t *testing.T) {
	min, max := t0.Add(-24*time.Hour), t0.Add(time.Hour)
	e := core.UsageEvent{Time: t0, Tokens: core.Tokens{Input: 1_000_000}, Project: "/Users/me/code/Tally"}
	if !NormalizeEvent(&e, "claude", min, max, false) {
		t.Fatal("dropped")
	}
	if e.Provider != "claude" || e.Source != core.SourceLocalLog || e.Model != "unknown" || e.Project != "Tally" {
		t.Fatalf("defaults: %+v", e)
	}
	e2 := core.UsageEvent{Time: t0, Model: "claude-sonnet-4-5", Tokens: core.Tokens{Input: 1_000_000}}
	NormalizeEvent(&e2, "claude", min, max, false)
	if e2.CostUSD < 2.99 || e2.CostUSD > 3.01 {
		t.Fatalf("cost fill: %v", e2.CostUSD)
	}
	old := core.UsageEvent{Time: min.Add(-time.Second), Tokens: core.Tokens{Input: 1}}
	future := core.UsageEvent{Time: max.Add(time.Second), Tokens: core.Tokens{Input: 1}}
	empty := core.UsageEvent{Time: t0}
	if NormalizeEvent(&old, "x", min, max, false) || NormalizeEvent(&future, "x", min, max, false) || NormalizeEvent(&empty, "x", min, max, false) {
		t.Fatal("should drop old/future/empty events")
	}
}

func TestMergeChangedDetection(t *testing.T) {
	ledger := &state.Buckets{Items: map[string]*state.BucketRecord{}}
	evs := []core.UsageEvent{ev("m", t0, 10, 1, ""), ev("m", t0.Add(time.Hour), 5, 1, "")}

	if n := Merge(ledger, Bucketize(evs), false); n != 2 {
		t.Fatalf("first merge changed=%d", n)
	}
	rows, keys := Pending(ledger, nil)
	if len(rows) != 2 || rows[0].Hour != "2026-10-26T15:00:00Z" {
		t.Fatalf("pending %+v", rows)
	}
	for _, k := range keys { // simulate successful upload
		ledger.Items[k].UploadedHash = ledger.Items[k].Hash
	}
	if n := Merge(ledger, Bucketize(evs), false); n != 0 {
		t.Fatalf("identical merge changed=%d", n)
	}
	if rows, _ := Pending(ledger, nil); len(rows) != 0 {
		t.Fatalf("nothing should be pending, got %d", len(rows))
	}
	// Growth in one hour → only that bucket pending.
	evs = append(evs, ev("m", t0.Add(10*time.Minute), 3, 0, ""))
	if n := Merge(ledger, Bucketize(evs), false); n != 1 {
		t.Fatalf("growth changed=%d", n)
	}
	rows, _ = Pending(ledger, nil)
	if len(rows) != 1 || rows[0].InputTokens != 13 || rows[0].Requests != 2 {
		t.Fatalf("pending after growth %+v", rows)
	}
	// Partial collection (smaller numbers) never shrinks an incremental bucket.
	partial := []core.UsageEvent{ev("m", t0, 1, 0, "")}
	Merge(ledger, Bucketize(partial), false)
	rows, _ = Pending(ledger, nil)
	if len(rows) != 1 || rows[0].InputTokens != 13 {
		t.Fatalf("max-merge violated: %+v", rows)
	}
	// Replace (authoritative vendor totals) overwrites, even downward.
	Merge(ledger, Bucketize(partial), true)
	rows, _ = Pending(ledger, nil)
	if len(rows) != 1 || rows[0].InputTokens != 1 {
		t.Fatalf("replace not applied: %+v", rows)
	}
	// Retention pruning.
	ledger.Prune(t0.Add(30 * time.Minute))
	if len(ledger.Items) != 1 {
		t.Fatalf("prune left %d", len(ledger.Items))
	}
}

func TestMergeAccountsAndLimits(t *testing.T) {
	accts := MergeAccounts([]core.Account{
		{Provider: "claude", AccountKey: "a", Label: ""},
		{Provider: "claude", AccountKey: "a", Label: "me@x.com", PlanName: "Max"},
		{Provider: "codex", AccountKey: "b"},
	})
	if len(accts) != 2 || accts[0].Label != "me@x.com" || accts[0].PlanName != "Max" {
		t.Fatalf("accounts %+v", accts)
	}
	lims := MergeLimits([]core.Limit{
		{Provider: "claude", AccountKey: "a", Window: "session", UsedPercent: core.F64(1)},
		{Provider: "claude", AccountKey: "a", Window: "session", UsedPercent: core.F64(2)},
		{Provider: "claude", AccountKey: "a", Window: "weekly"},
	})
	if len(lims) != 2 || *lims[0].UsedPercent != 2 {
		t.Fatalf("limits %+v", lims)
	}
}

// A vendor correction to $0 (refund, re-rated usage) must reach the ledger and the
// server; before, all-zero events were dropped and the old $10 stayed forever.
func TestAuthoritativeZeroCorrection(t *testing.T) {
	min, max := t0.Add(-24*time.Hour), t0.Add(time.Hour)
	bill := func(cost float64) core.UsageEvent {
		return core.UsageEvent{Provider: "deepseek", AccountKey: "a", Model: "deepseek-chat", Time: t0,
			Source: core.SourceBillingAPI, CostUSD: cost}
	}
	ledger := &state.Buckets{Items: map[string]*state.BucketRecord{}}
	first := []core.UsageEvent{bill(10)}
	if !NormalizeEvent(&first[0], "deepseek", min, max, true) {
		t.Fatal("dropped $10 event")
	}
	Merge(ledger, Bucketize(first), true)
	rows, keys := Pending(ledger, nil)
	if len(rows) != 1 || rows[0].CostUSD != 10 {
		t.Fatalf("first rows %+v", rows)
	}
	for _, k := range keys {
		ledger.Items[k].UploadedHash = ledger.Items[k].Hash
	}

	zero := bill(0)
	if !NormalizeEvent(&zero, "deepseek", min, max, true) {
		t.Fatal("authoritative zero correction dropped")
	}
	if n := Merge(ledger, Bucketize([]core.UsageEvent{zero}), true); n != 1 {
		t.Fatalf("correction changed=%d", n)
	}
	rows, _ = Pending(ledger, nil)
	if len(rows) != 1 || rows[0].CostUSD != 0 {
		t.Fatalf("correction not pending: %+v", rows)
	}

	// A zero bucket we never reported creates nothing.
	other := bill(0)
	other.Model = "deepseek-reasoner"
	NormalizeEvent(&other, "deepseek", min, max, true)
	Merge(ledger, Bucketize([]core.UsageEvent{other}), true)
	if len(ledger.Items) != 1 {
		t.Fatalf("zero bucket created a ledger row: %d items", len(ledger.Items))
	}
	// Incremental (non-authoritative) and local-log zeros are still dropped.
	inc := bill(0)
	local := core.UsageEvent{Time: t0, Source: core.SourceLocalLog}
	if NormalizeEvent(&inc, "deepseek", min, max, false) || NormalizeEvent(&local, "x", min, max, true) {
		t.Fatal("non-authoritative zero kept")
	}
}

// An event the provider left unpriced is priced at the rate in effect when it happened,
// not the rate at sync time: re-collecting it after a price change (a full re-sync, a
// new machine reading old logs) yields the same bucket as before. gpt-5.6 went from
// $4/$20 to $5/$30 per million in the 2026-12-04 pricing table.
func TestNormalizeEventPricesAtEventTime(t *testing.T) {
	change := time.Date(2026, 12, 4, 23, 59, 26, 0, time.UTC)
	price := func(at time.Time) float64 {
		t.Helper()
		e := core.UsageEvent{Provider: "codex", Model: "gpt-5.6", Time: at, Tokens: core.Tokens{Input: 1_000_000, Output: 1_000_000}, Requests: 1}
		if !NormalizeEvent(&e, "codex", at.Add(-time.Hour), at.Add(time.Hour), false) {
			t.Fatal("event dropped")
		}
		return e.CostUSD
	}
	if got := price(change.Add(-72 * time.Hour)); got < 23.999 || got > 24.001 {
		t.Errorf("usage before the change: $%g, want $24", got)
	}
	if got := price(change.Add(24 * time.Hour)); got < 34.999 || got > 35.001 {
		t.Errorf("usage after the change: $%g, want $35", got)
	}
}
