//go:build realdata

// Package realcheck validates the CLI-agent providers against the real files on this
// machine. Prints ONLY aggregates (counts, token sums, models, windows) — never paths,
// prompts or credentials. Run:
//
//	go test -tags realdata -v ./internal/providers/cliagentkit/internal/realcheck/
package realcheck

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/amp"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/copilot"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/factory"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/gemini"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/kilo"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/kiro"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/opencode"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/opencodego"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/pi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/qoder"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/xkiro"
)

var ids = []string{"gemini", "opencode", "opencodego", "pi", "amp", "factory", "kilo", "kiro", "xkiro", "qoder", "copilot"}

func TestRealData(t *testing.T) {
	home, _ := os.UserHomeDir()
	now := time.Now().UTC()
	for _, id := range ids {
		p, ok := core.Get(id)
		if !ok {
			t.Fatalf("%s not registered", id)
		}
		env := &core.Env{
			Home: home, OS: runtime.GOOS, HTTP: &http.Client{Timeout: 10 * time.Second},
			Since: now.AddDate(0, 0, -90), Now: now, Options: map[string]string{},
			Logf: func(f string, a ...any) { fmt.Printf("    log: "+f+"\n", a...) },
		}
		start := time.Now()
		det := p.Detect(env)
		detDur := time.Since(start)
		fmt.Printf("== %-10s detect=%v (%s)\n", id, det, detDur.Round(time.Millisecond))
		if !det {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		res, err := p.Collect(ctx, env)
		cancel()
		if err != nil {
			fmt.Printf("    error: %v\n", err)
		}
		if res == nil {
			continue
		}
		var tot core.Tokens
		cost := 0.0
		models := map[string]int{}
		projects := map[string]bool{}
		keys := map[string]bool{}
		dups := 0
		for _, e := range res.Events {
			tot.Add(e.Tokens)
			cost += e.CostUSD
			models[e.Model]++
			projects[e.Project] = true
			if e.DedupeKey != "" {
				if keys[e.DedupeKey] {
					dups++
				}
				keys[e.DedupeKey] = true
			}
		}
		var ms []string
		for m, n := range models {
			ms = append(ms, fmt.Sprintf("%d models-entry", n))
			_ = m
		}
		sort.Strings(ms)
		fmt.Printf("    events=%d distinctModels=%d projects=%d dupKeys=%d tokens(in=%d out=%d cr=%d cw=%d reas=%d) cost=$%.4f\n",
			len(res.Events), len(models), len(projects), dups, tot.Input, tot.Output, tot.CacheRead, tot.CacheWrite, tot.Reasoning, cost)
		for _, a := range res.Accounts {
			fmt.Printf("    account: key?=%v label?=%v plan=%q billing=%s\n", a.AccountKey != "", a.Label != "", a.PlanName, a.BillingMode)
		}
		for _, l := range res.Limits {
			up := -1.0
			if l.UsedPercent != nil {
				up = *l.UsedPercent
			}
			fmt.Printf("    limit: %s unit=%s used%%=%.1f resets=%v\n", l.Window, l.Unit, up, l.ResetsAt != nil)
		}
	}
}
