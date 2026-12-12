package pricing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func day(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }

func f(v float64) *float64 { return &v }

// The scenario from the bug report: $1/$5 one week, $0.50/$4 the next.
func TestPriceChangeOnlyAffectsLaterUsage(t *testing.T) {
	week1 := &Table{
		Models:  map[string]Price{"acme-large": {Input: 1e-6, Output: 5e-6}, "acme-small": {Input: 1e-7, Output: 2e-7}, "acme-old": {Input: 3e-6, Output: 3e-6}},
		Aliases: map[string]string{"acme": "acme-large", "acme-mini": "acme-small"},
	}
	week2 := &Table{
		Models:  map[string]Price{"acme-large": {Input: 5e-7, Output: 4e-6}, "acme-small": {Input: 1e-7, Output: 2e-7}, "acme-xl": {Input: 9e-6, Output: 9e-6}},
		Aliases: map[string]string{"acme": "acme-xl"},
	}
	Supersede(week1, week2, day(8))
	bare, _ := index(week2)
	at := func(model string, when time.Time) (Price, string, bool) {
		r := resolve(week2, bare, "acme", model, when)
		return r.p, r.key, r.ok
	}

	tok := core.Tokens{Input: 1_000_000, Output: 1_000_000}
	for _, c := range []struct {
		model string
		when  time.Time
		want  float64 // 0 = not priced
	}{
		{"acme-large", day(3), 6},                   // old usage keeps the old rate
		{"acme-large", day(8).Add(-time.Second), 6}, // right up to the change
		{"acme-large", day(8), 4.5},                 // new usage gets the new rate
		{"acme-large", time.Time{}, 4.5},            // zero time = latest
		{"acme-large-20260101", day(3), 6},          // via date stripping
		{"acme-large-thinking", day(3), 6},          // via prefix fallback
		{"acme-large-thinking", day(9), 4.5},        //
		{"acme-small", day(3), 0.3},                 // unchanged price: no history needed
		{"acme-old", day(3), 6},                     // dropped model still prices its past usage
		{"acme-old-thinking", day(3), 6},            // … also through the prefix fallback
		{"acme-old", day(9), 0},                     // … but not usage after it was dropped
		{"acme-xl", day(3), 18},                     // new model: first known price applies backward
		{"acme", day(3), 6},                         // alias resolved as it was then
		{"acme", day(9), 18},                        // alias retargeted
		{"acme-mini", day(3), 0.3},                  // dropped alias still resolves past usage
		{"acme-mini", day(9), 0},                    //
	} {
		p, key, ok := at(c.model, c.when)
		got := 0.0
		if ok {
			got = p.Cost(tok)
		}
		if !approx(got, c.want) {
			t.Errorf("%s at %s → %q: cost %g, want %g", c.model, c.when.Format("Jan 2 15:04:05"), key, got, c.want)
		}
	}

	// A third week: changes stack, each period keeps its own rate.
	week3 := &Table{Models: map[string]Price{"acme-large": {Input: 2e-6, Output: 2e-6, CacheRead: f(1e-7)}}, Aliases: map[string]string{}}
	Supersede(week2, week3, day(15))
	bare, bounds := index(week3)
	if len(bounds) != 2 {
		t.Fatalf("boundaries %v", bounds)
	}
	for when, want := range map[time.Time]float64{day(3): 6, day(10): 4.5, day(20): 4} {
		if r := resolve(week3, bare, "", "acme-large", when); !r.ok || !approx(r.p.Cost(tok), want) {
			t.Errorf("week3 at %s: %+v, want cost %g", when.Format("Jan 2"), r, want)
		}
	}
	// Adding only a cache rate is a change too (it changes what cached tokens cost).
	if h := week3.History.Models["acme-large"]; len(h) != 2 || h[1].CacheRead != nil || !h[1].Until.Equal(day(15)) {
		t.Errorf("history %+v", h)
	}
	// Regenerating with nothing changed adds nothing.
	same := &Table{Models: week3.Models, Aliases: week3.Aliases}
	Supersede(week3, same, day(22))
	if a, b := len(same.History.Models["acme-large"]), len(week3.History.Models["acme-large"]); a != b {
		t.Errorf("unchanged regeneration grew history: %d → %d", b, a)
	}
}

// History must survive the JSON round trip the generator and the agent rely on.
func TestHistoryJSON(t *testing.T) {
	prev := &Table{Models: map[string]Price{"m": {Input: 1e-6, Output: 5e-6, CacheRead: f(1e-7)}}, Aliases: map[string]string{"a": "m"}}
	next := &Table{Models: map[string]Price{"m": {Input: 2e-6, Output: 5e-6}}, Aliases: map[string]string{}}
	Supersede(prev, next, day(8))
	b, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"m":[{"until":"2026-01-08T00:00:00Z","input":0.000001,"output":0.000005,"cache_read":1e-7}]`) {
		t.Fatalf("unexpected encoding: %s", b)
	}
	var back Table
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	h := back.History.Models["m"]
	if len(h) != 1 || !h[0].Until.Equal(day(8)) || !h[0].Price.Equal(prev.Models["m"]) || back.History.Aliases["a"][0].Target != "m" {
		t.Fatalf("round trip lost history: %+v", back.History)
	}
}

// The embedded table: every superseded price is what LookupAt returns just before its
// Until, and the latest price right at the last Until.
func TestEmbeddedHistory(t *testing.T) {
	table := Embedded()
	if len(table.History.Models) == 0 {
		t.Fatal("embedded table has no price history (regenerated from an empty file? see scripts/genpricing -replay)")
	}
	for k, hist := range table.History.Models {
		var prevUntil time.Time
		for _, h := range hist {
			if !h.Until.After(prevUntil) {
				t.Errorf("%s: history not strictly ascending at %s", k, h.Until)
			}
			prevUntil = h.Until
			if p, ok := table.modelAt(k, h.Until.Add(-time.Nanosecond)); !ok || !p.Equal(h.Price) {
				t.Errorf("%s just before %s: got %+v, want %+v", k, h.Until, p, h.Price)
			}
		}
		cur, has := table.Models[k]
		if p, ok := table.modelAt(k, prevUntil); ok != has || (ok && !p.Equal(cur)) {
			t.Errorf("%s at %s: got %+v/%v, want latest %+v/%v", k, prevUntil, p, ok, cur, has)
		}
	}
	// gpt-5.6 went from $4/$20 to $5/$30 per million in the 2026-12-04 table.
	tok := core.Tokens{Input: 1_000_000, Output: 1_000_000}
	before := CostAt("codex", "gpt-5.6", time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), tok)
	after := CostAt("codex", "gpt-5.6", time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC), tok)
	if !approx(before, 24) || !approx(after, 35) || !approx(Cost("codex", "gpt-5.6", tok), 35) {
		t.Errorf("gpt-5.6: before %g (want 24), after %g (want 35)", before, after)
	}
	// Same answer on every call (memoised per epoch) and for any time within an epoch.
	if again := CostAt("codex", "gpt-5.6", time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), tok); !approx(again, 24) {
		t.Errorf("gpt-5.6 mid-November: %g", again)
	}
}

func TestJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	j := LoadJournal(path)
	if _, ok := j.PriceAt("m", day(1)); ok {
		t.Fatal("empty journal priced a model")
	}
	old, cut := Price{Input: 1e-6, Output: 5e-6}, Price{Input: 5e-7, Output: 4e-6}
	if !j.Observe(day(5), map[string]Price{"m": old}) || j.Observe(day(6), map[string]Price{"m": old}) {
		t.Fatal("Observe should report only new or changed prices")
	}
	if !j.Observe(day(8), map[string]Price{"m": cut}) {
		t.Fatal("price change not recorded")
	}
	if err := j.Save(path); err != nil {
		t.Fatal(err)
	}
	j = LoadJournal(path)
	for when, want := range map[time.Time]Price{day(1): old, day(5): old, day(7): old, day(8): cut, day(20): cut} {
		if p, ok := j.PriceAt("m", when); !ok || !p.Equal(want) {
			t.Errorf("at %s: %+v, want %+v", when.Format("Jan 2"), p, want)
		}
	}
	// A model the catalog stopped listing keeps its last price; a clock that went
	// backwards can't insert an out-of-order entry.
	if j.Observe(day(9), map[string]Price{}) || j.Observe(day(2), map[string]Price{"m": old}) {
		t.Error("journal changed unexpectedly")
	}
	if p, _ := j.PriceAt("m", day(9)); !p.Equal(cut) {
		t.Errorf("dropped model: %+v", p)
	}
}

// Usage has to be priced at the time it happened: the untimed Cost/Lookup re-price old
// usage on every price change, so nothing that collects usage may call them.
func TestNoUntimedPricingOfUsage(t *testing.T) {
	re := regexp.MustCompile(`\bpricing\.(Cost|Lookup)\(`)
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == "../pricing" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				t.Errorf("%s:%d: use pricing.CostAt / pricing.LookupAt with the usage time: %s", path, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
