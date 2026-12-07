// Package uraioncode implements the "uraioncode" provider: model usage recorded by
// UraionCode (the uraioncode CLI, `uraioncode serve` and the UraionCode desktop app, which
// all share one engine and one database).
//
// UraionCode keeps a usage ledger in uraioncode.db: one row per finished model step, with
// disjoint token counts (input excludes cache, output excludes reasoning), the cost it
// recorded and a billing kind. Rows survive session deletion. Builds from before the ledger
// are read from their step-finish parts instead, the same rows the ledger backfills from.
//
// Events are grouped into one Tally account per billing route (ChatGPT subscription, Claude
// subscription, local models, each pay-per-token provider). Turns run by the claude-code
// passthrough are skipped: that is the user's own Claude Code, which writes its own session
// logs, and Tally's claude provider already counts them. See agent/docs/providers/cliagents.md.
package uraioncode

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "uraioncode"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "UraionCode",
		Kinds:       []core.Kind{core.KindLocalLogs},
		DefaultOn:   true,
		Description: "UraionCode (CLI, server and desktop app) model usage from its local usage ledger",
		Docs:        "Reads ~/.local/share/uraioncode/uraioncode.db read-only (URAIONCODE_DATA_DIR, XDG_DATA_HOME, option db_path). Options: include_claude_code=true, chatgpt_limits=auto|on|off",
	}
}

func (provider) Detect(env *core.Env) bool { return len(dataDirs(env)) > 0 }

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cutoff := env.Since.Truncate(time.Hour)
	local := loopbackProviders(env)
	includePassthrough := env.Options["include_claude_code"] == "true"

	res := &core.Result{}
	routes := map[string]*route{}
	var errs []error
	var chatgptLimits []rateSnapshot
	for _, dir := range dataDirs(env) {
		if ctx.Err() != nil {
			break
		}
		rows, err := readStore(ctx, dbFile(dir), cutoff)
		if err != nil {
			kit.Logf(env, "uraioncode: skip unreadable database")
			errs = append(errs, err)
		}
		for _, r := range rows {
			rt := classify(r.provider, r.kind, local)
			if rt.id == passthroughRoute && !includePassthrough {
				continue
			}
			ev, ok := toEvent(r, rt, env.Home)
			if !ok {
				continue
			}
			observe(routes, rt, r)
			res.Events = append(res.Events, ev)
		}
		if snap, ok := readRateSnapshot(dir); ok {
			chatgptLimits = append(chatgptLimits, snap)
		}
	}
	res.Events = kit.FilterSince(env, res.Events)

	if snap, ok := newest(chatgptLimits); ok && wantChatGPTLimits(env) {
		rt := classify(chatgptProvider, "plan", nil)
		observe(routes, rt, row{})
		res.Limits = snap.limits(rt.key(), env.Now)
	}

	keys := make([]string, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		res.Accounts = append(res.Accounts, routes[k].account())
	}
	if ctx.Err() != nil {
		errs = append(errs, ctx.Err())
	}
	return res, errors.Join(errs...)
}

func observe(routes map[string]*route, rt route, r row) {
	cur := routes[rt.id]
	if cur == nil {
		cur = &rt
		routes[rt.id] = cur
	}
	if r.kind == "metered" {
		cur.sawMetered = true
	}
}

func toEvent(r row, rt route, home string) (core.UsageEvent, bool) {
	t := core.Tokens{
		Input:      max(0, r.input),
		Output:     max(0, r.output),
		CacheRead:  max(0, r.cacheRead),
		CacheWrite: max(0, r.cacheWrite),
		Reasoning:  max(0, r.reasoning),
	}
	if t.Total() == 0 || r.at.IsZero() {
		return core.UsageEvent{}, false
	}
	model := strings.TrimSpace(r.model)
	if model == "" {
		model = "unknown"
	}
	cost := 0.0
	if rt.billing != core.BillingFree {
		cost = kit.CostOf(rt.pricing, model, r.at, t, r.cost)
	}
	return core.UsageEvent{
		Provider:   id,
		AccountKey: rt.key(),
		Model:      model,
		Project:    projectOf(r, home),
		Time:       r.at.UTC(),
		Source:     core.SourceLocalLog,
		Tokens:     t,
		Requests:   1,
		CostUSD:    cost,
		DedupeKey:  "uraioncode:" + r.partID,
	}, true
}
