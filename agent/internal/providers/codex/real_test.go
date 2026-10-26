package codex

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// TestRealCodex validates against the real ~/.codex on this machine, read-only, printing only
// aggregates. Run with: TALLY_REAL_CODEX=1 go test -run TestRealCodex -v ./internal/providers/codex/
func TestRealCodex(t *testing.T) {
	if os.Getenv("TALLY_REAL_CODEX") == "" {
		t.Skip("set TALLY_REAL_CODEX=1")
	}
	home, _ := os.UserHomeDir()
	// Legacy-path check: strip ledger rows and parse token_count snapshots only.
	var legacyTok core.Tokens
	for _, f := range rolloutFiles(filepath.Join(home, ".codex")) {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var keep []string
		for _, ln := range strings.Split(string(b), "\n") {
			if !strings.Contains(ln, `"type":"token_usage_record"`) {
				keep = append(keep, ln)
			}
		}
		evs, _ := parseRollout(strings.NewReader(strings.Join(keep, "\n")))
		legacyTok.Add(sumTokens(dedupe(evs)))
	}
	t.Logf("legacy-only path: input(incl cached)=%d output(incl reasoning)=%d", legacyTok.Input+legacyTok.CacheRead+legacyTok.CacheWrite, legacyTok.Output+legacyTok.Reasoning)

	env := &core.Env{Home: home, OS: "darwin", Cache: &memCache{}, Now: time.Now(),
		Since: time.Now().AddDate(0, 0, -90), HTTP: &http.Client{Timeout: 10 * time.Second},
		Logf: func(f string, a ...any) { t.Logf(f, a...) }}
	if os.Getenv("TALLY_REAL_CODEX_NOAPI") != "" {
		env.Options = map[string]string{"usage_api": "false"}
	}
	p := &Provider{}
	t.Logf("detect=%v", p.Detect(env))
	start := time.Now()
	res, err := p.Collect(context.Background(), env)
	t.Logf("collect took %v err=%v", time.Since(start), err)
	evs := dedupe(res.Events)
	tok := sumTokens(evs)
	cost := 0.0
	models := map[string]int{}
	projects := map[string]bool{}
	ledger, legacy := 0, 0
	acctKeys := map[string]bool{}
	for _, e := range evs {
		cost += e.CostUSD
		models[e.Model]++
		projects[e.Project] = true
		acctKeys[e.AccountKey] = true
		if len(e.DedupeKey) > len(keyLedger) && e.DedupeKey[:len(keyLedger)] == keyLedger {
			ledger++
		} else {
			legacy++
		}
	}
	t.Logf("events raw=%d deduped=%d (ledger=%d legacy=%d) accountKeys=%d projects=%d", len(res.Events), len(evs), ledger, legacy, len(acctKeys), len(projects))
	t.Logf("tokens input=%d cacheRead=%d cacheWrite=%d output=%d reasoning=%d total=%d", tok.Input, tok.CacheRead, tok.CacheWrite, tok.Output, tok.Reasoning, tok.Total())
	t.Logf("raw-equivalent: input(incl cached)=%d output(incl reasoning)=%d api_equiv_cost=$%.2f", tok.Input+tok.CacheRead+tok.CacheWrite, tok.Output+tok.Reasoning, cost)
	names := make([]string, 0, len(models))
	for m := range models {
		names = append(names, m)
	}
	sort.Strings(names)
	for _, m := range names {
		t.Logf("model %s: %d events", m, models[m])
	}
	for _, a := range res.Accounts {
		price := "nil"
		if a.PlanMonthlyUSD != nil {
			price = "set"
		}
		t.Logf("account: plan=%q billing=%s price=%s hasLabel=%v hasKey=%v", a.PlanName, a.BillingMode, price, a.Label != "", a.AccountKey != "")
	}
	for _, l := range res.Limits {
		pct := -1.0
		if l.UsedPercent != nil {
			pct = *l.UsedPercent
		}
		rs := "nil"
		if l.ResetsAt != nil {
			rs = time.Until(*l.ResetsAt).Round(time.Minute).String()
		}
		t.Logf("limit %s (%s): used=%.1f%% resets_in=%s unit=%s", l.Window, l.Label, pct, rs, l.Unit)
	}
}
