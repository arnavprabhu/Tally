package pricing

import (
	_ "embed"
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

//go:embed pricing.json
var embedded []byte

// Price is USD per token. Nil cache rates fall back to the input rate.
type Price struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`
}

// Table is the on-disk/embedded format (also served at /api/pricing and kept per
// machine as the live table). Models and
// Aliases are the latest values; History holds what they were before each change.
type Table struct {
	Version   string            `json:"version"`
	Generated string            `json:"generated_at"`
	Source    string            `json:"source"`
	Unit      string            `json:"unit"`
	Aliases   map[string]string `json:"aliases"`
	Models    map[string]Price  `json:"models"`
	History   History           `json:"history"`
}

// History records superseded prices and alias targets, per table key, oldest first.
// An entry applies to usage strictly before its Until; usage at or after the last
// entry's Until gets the latest value (or nothing, when the key has since been
// removed). A key's first known value applies to all earlier usage, so adding a model
// to the table prices its past usage too and needs no history entry.
type History struct {
	Models  map[string][]PastPrice `json:"models,omitempty"`
	Aliases map[string][]PastAlias `json:"aliases,omitempty"`
}

// PastPrice is the price a model had for usage before Until.
type PastPrice struct {
	Until time.Time `json:"until"`
	Price
}

// PastAlias is the target an alias had for usage before Until.
type PastAlias struct {
	Until  time.Time `json:"until"`
	Target string    `json:"target"`
}

type lookupResult struct {
	key string
	p   Price
	ok  bool
}

// active is the table lookups go through, with what is derived from it.
type active struct {
	table    *Table
	bareKeys []string    // keys without '/', longest first (for prefix fallback)
	epochs   []time.Time // every distinct History Until, ascending
	memo     sync.Map    // epoch+"\x00"+provider+"\x00"+model -> lookupResult
}

var (
	activeMu sync.Mutex
	cur      atomic.Pointer[active]
	liveFile string // see UseLiveFile
)

// current returns the active table, loading it on first use: this machine's live table
// when UseLiveFile named one that exists, else the embedded table.
func current() *active {
	if a := cur.Load(); a != nil {
		return a
	}
	activeMu.Lock()
	defer activeMu.Unlock()
	if a := cur.Load(); a != nil {
		return a
	}
	t := readTable(liveFile)
	if t == nil {
		t = Embedded()
	}
	a := newActive(t)
	cur.Store(a)
	return a
}

func newActive(t *Table) *active {
	a := &active{table: t}
	a.bareKeys, a.epochs = index(t)
	return a
}

// Embedded returns a fresh copy of the table built into this binary: the prices as of
// the release, and the seed of a machine's live table.
func Embedded() *Table {
	t := &Table{}
	if err := json.Unmarshal(embedded, t); err != nil || t.Models == nil {
		t = &Table{Version: "invalid", Models: map[string]Price{}}
	}
	if t.Aliases == nil {
		t.Aliases = map[string]string{}
	}
	return t
}

// readTable reads a table file; nil when path is empty or the file is missing,
// unreadable or holds no models.
func readTable(path string) *Table {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	t := &Table{}
	if json.Unmarshal(b, t) != nil || len(t.Models) == 0 {
		return nil
	}
	if t.Aliases == nil {
		t.Aliases = map[string]string{}
	}
	return t
}

// UseLiveFile makes the table saved at path (written by Live.Refresh) the active one
// from the next lookup on, when it exists; otherwise the embedded table stays. Call it
// once at start-up, before anything is priced.
func UseLiveFile(path string) {
	activeMu.Lock()
	defer activeMu.Unlock()
	liveFile = path
	cur.Store(nil)
}

// Use makes t the active table. The caller must not modify t afterwards.
func Use(t *Table) {
	activeMu.Lock()
	defer activeMu.Unlock()
	cur.Store(newActive(t))
}

// Current returns the active table. It is shared: read it, never modify it.
func Current() *Table { return current().table }

// index sorts t's history oldest first and returns the prefix-fallback keys (every
// bare model key the table has or ever had) and the history boundaries.
func index(t *Table) (bare []string, bounds []time.Time) {
	seenKey := map[string]bool{}
	addKey := func(k string) {
		if !seenKey[k] && !strings.Contains(k, "/") && len(k) >= 4 {
			seenKey[k] = true
			bare = append(bare, k)
		}
	}
	seenTime := map[int64]bool{}
	addTime := func(u time.Time) {
		if !seenTime[u.UnixNano()] {
			seenTime[u.UnixNano()] = true
			bounds = append(bounds, u)
		}
	}
	for k := range t.Models {
		addKey(k)
	}
	for k, h := range t.History.Models {
		addKey(k)
		sort.SliceStable(h, func(i, j int) bool { return h[i].Until.Before(h[j].Until) })
		for _, e := range h {
			addTime(e.Until)
		}
	}
	for _, h := range t.History.Aliases {
		sort.SliceStable(h, func(i, j int) bool { return h[i].Until.Before(h[j].Until) })
		for _, e := range h {
			addTime(e.Until)
		}
	}
	sort.Slice(bare, func(i, j int) bool {
		if len(bare[i]) != len(bare[j]) {
			return len(bare[i]) > len(bare[j])
		}
		return bare[i] < bare[j]
	})
	sort.Slice(bounds, func(i, j int) bool { return bounds[i].Before(bounds[j]) })
	return bare, bounds
}

// CostAt returns the API-equivalent USD cost of tokens used at the given time, at the
// price in effect then. It depends only on its arguments and the table's history, so
// re-reading old usage after a price change gives the cost it had when first recorded.
// See package doc for token semantics. A zero time means the latest price.
func CostAt(provider, model string, at time.Time, t core.Tokens) float64 {
	p, _, ok := LookupAt(provider, model, at)
	if !ok {
		return 0
	}
	return p.Cost(t)
}

// Cost prices tokens at the LATEST price, whenever they were used.
//
// Deprecated: usage must be priced with CostAt and the time it happened; Cost re-prices
// old usage whenever a price changes. Kept for callers with no usage time at all.
func Cost(provider, model string, t core.Tokens) float64 {
	return CostAt(provider, model, time.Time{}, t)
}

// Cost prices tokens with this price (see package doc).
func (p Price) Cost(t core.Tokens) float64 {
	cr, cw := p.Input, p.Input
	if p.CacheRead != nil {
		cr = *p.CacheRead
	}
	if p.CacheWrite != nil {
		cw = *p.CacheWrite
	}
	c := float64(nonNeg(t.Input))*p.Input +
		float64(nonNeg(t.Output)+nonNeg(t.Reasoning))*p.Output +
		float64(nonNeg(t.CacheRead))*cr +
		float64(nonNeg(t.CacheWrite))*cw
	return c
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

// Version returns the active table's version.
func Version() string { return current().table.Version }

// Raw returns the embedded pricing.json bytes.
func Raw() []byte { return embedded }

// Lookup resolves a model name to its latest price. Returns the matched table key.
func Lookup(provider, model string) (Price, string, bool) {
	return LookupAt(provider, model, time.Time{})
}

// LookupAt resolves a model name to the price in effect at the given time (a zero
// time means the latest). Returns the matched table key.
func LookupAt(provider, model string, at time.Time) (Price, string, bool) {
	a := current()
	// Every time between two history boundaries resolves alike, so memoise per epoch.
	epoch := len(a.epochs)
	if !at.IsZero() {
		epoch = sort.Search(len(a.epochs), func(i int) bool { return a.epochs[i].After(at) })
	}
	mk := strconv.Itoa(epoch) + "\x00" + provider + "\x00" + model
	if v, ok := a.memo.Load(mk); ok {
		r := v.(lookupResult)
		return r.p, r.key, r.ok
	}
	r := resolve(a.table, a.bareKeys, provider, model, at)
	a.memo.Store(mk, r)
	return r.p, r.key, r.ok
}

// modelAt is the price key k had at the given time (zero = latest).
func (t *Table) modelAt(k string, at time.Time) (Price, bool) {
	if !at.IsZero() {
		for _, h := range t.History.Models[k] {
			if at.Before(h.Until) {
				return h.Price, true
			}
		}
	}
	p, ok := t.Models[k]
	return p, ok
}

// aliasAt is the target alias k had at the given time (zero = latest).
func (t *Table) aliasAt(k string, at time.Time) (string, bool) {
	if !at.IsZero() {
		for _, h := range t.History.Aliases[k] {
			if at.Before(h.Until) {
				return h.Target, true
			}
		}
	}
	a, ok := t.Aliases[k]
	return a, ok
}

func resolve(table *Table, bareKeys []string, provider, model string, at time.Time) lookupResult {
	cands := candidates(provider, model)
	if len(cands) == 0 {
		return lookupResult{}
	}
	try := func(k string) (lookupResult, bool) {
		if p, ok := table.modelAt(k, at); ok {
			return lookupResult{key: k, p: p, ok: true}, true
		}
		if a, ok := table.aliasAt(k, at); ok {
			if p, ok := table.modelAt(a, at); ok {
				return lookupResult{key: a, p: p, ok: true}, true
			}
		}
		return lookupResult{}, false
	}
	for _, c := range cands {
		if r, ok := try(c); ok {
			return r
		}
	}
	// Prefix fallback: "gpt-5-codex-high" → "gpt-5-codex", "claude-opus-4-5-thinking" → "claude-opus-4-5".
	for _, c := range cands {
		if strings.Contains(c, "/") {
			continue
		}
		for _, k := range bareKeys {
			if len(k) < len(c) && strings.HasPrefix(c, k) {
				if next := c[len(k)]; next == '-' || next == ':' || next == '_' {
					if r, ok := try(k); ok {
						return r
					}
				}
			}
		}
	}
	// Family fallback for bare Claude family names ("opus", "claude-sonnet-thinking").
	last := cands[len(cands)-1]
	for _, fam := range []string{"opus", "sonnet", "haiku", "fable", "mythos"} {
		if strings.Contains(last, fam) && (last == fam || strings.Contains(last, "claude")) {
			if r, ok := try(fam); ok {
				return r
			}
		}
	}
	return lookupResult{}
}
