package claude

import (
	"context"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// TestRealDataAggregates validates read-only against the real ~/.claude on this machine.
// Opt-in: TALLY_REAL=1 go test -run RealData -v ./internal/providers/claude/
// Prints ONLY aggregate counts (no paths, prompts, ids or project names).
func TestRealDataAggregates(t *testing.T) {
	if os.Getenv("TALLY_REAL") != "1" {
		t.Skip("set TALLY_REAL=1 to scan the real ~/.claude (aggregates only)")
	}
	home, _ := os.UserHomeDir()
	now := time.Now()
	env := &core.Env{
		Home: home, OS: runtime.GOOS, Now: now, Since: now.AddDate(0, 0, -90),
		Options: map[string]string{"limits": "0"}, // no network, no keychain
		Logf:    func(string, ...any) {},
	}
	p := provider{}
	if !p.Detect(env) {
		t.Skip("claude not detected")
	}
	start := time.Now()
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Logf("collect error: %v", err)
	}
	t.Logf("collect took %s", time.Since(start).Round(time.Millisecond))
	t.Logf("files: %d", len(listJSONL(projectRoots(home, runtime.GOOS, env.Options))))
	for _, a := range res.Accounts {
		t.Logf("account: key_set=%v label_set=%v plan=%q billing=%s price_set=%v", a.AccountKey != "", a.Label != "", a.PlanName, a.BillingMode, a.PlanMonthlyUSD != nil)
	}
	type agg struct {
		events int
		tok    core.Tokens
		cost   float64
	}
	byModel := map[string]*agg{}
	keys := map[string]int{}
	projects := map[string]bool{}
	noKey, noProject := 0, 0
	for _, e := range res.Events {
		a := byModel[e.Model]
		if a == nil {
			a = &agg{}
			byModel[e.Model] = a
		}
		a.events++
		a.tok.Add(e.Tokens)
		a.cost += e.CostUSD
		if e.DedupeKey == "" {
			noKey++
		} else {
			keys[e.DedupeKey]++
		}
		if e.Project == "" {
			noProject++
		}
		projects[e.Project] = true
	}
	dups := 0
	for _, n := range keys {
		if n > 1 {
			dups += n - 1
		}
	}
	t.Logf("events=%d unique_keys=%d cross_file_dups=%d no_key=%d projects=%d no_project=%d", len(res.Events), len(keys), dups, noKey, len(projects), noProject)
	models := make([]string, 0, len(byModel))
	for m := range byModel {
		models = append(models, m)
	}
	sort.Strings(models)
	for _, m := range models {
		a := byModel[m]
		t.Logf("model=%-28s events=%7d in=%12d out=%12d cacheR=%14d cacheW=%12d cost=$%.2f", m, a.events, a.tok.Input, a.tok.Output, a.tok.CacheRead, a.tok.CacheWrite, a.cost)
	}
}
