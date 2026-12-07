// Package hermes implements the "hermes" provider: model usage recorded by Hermes Agent
// (Nous Research) in its session store, state.db, for every Hermes home on the machine
// (~/.hermes, $HERMES_HOME, and <root>/profiles/<name>).
//
// Hermes writes every API call's usage delta (main loop, auxiliary tasks, delegated
// subagents, cron, gateway) into session_model_usage, one cumulative row per
// (session, model, billing provider, base URL, billing mode, task) with first_seen /
// last_seen. There is no per-call table, so each row becomes one event placed at its
// first_seen hour (a stable slot: the row only grows, so max-merged hour buckets never
// double count). Sessions whose aggregate counters exceed their per-route rows (legacy
// data, gateway absolute updates) contribute the residual, mirroring Hermes' /insights.
//
// Events are grouped into one Tally account per billing route (Anthropic, OpenRouter,
// ChatGPT/Codex, Nous Portal, local models, ...) so subscription-included usage and
// pay-per-token usage stay distinguishable. See agent/docs/providers/hermes.md.
package hermes

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const (
	id = "hermes"
	// lookback matches the runtime's first-run window: rows are cumulative, so every hour
	// bucket that can still change must be re-emitted in full on each run.
	lookback = 90 * 24 * time.Hour
)

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Hermes Agent",
		Kinds:       []core.Kind{core.KindLocalLogs},
		DefaultOn:   true,
		Description: "Hermes Agent model usage (all providers it routes to) from its local session store",
		Docs:        "Reads ~/.hermes/state.db (+ profiles, $HERMES_HOME) read-only: per-session/model/route token counters",
	}
}

// homes returns Hermes home directories that contain a state.db (deduped, stable order).
func homes(env *core.Env) []string {
	var c []string
	if v := strings.TrimSpace(env.Options["homes"]); v != "" {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c = append(c, kit.ExpandHome(env.Home, p))
			}
		}
	}
	native := filepath.Join(env.Home, ".hermes"+strings.TrimSpace(os.Getenv("HERMES_DATA_DIR_SUFFIX")))
	roots := []string{native}
	if v := strings.TrimSpace(os.Getenv("HERMES_HOME")); v != "" {
		h := filepath.Clean(kit.ExpandHome(env.Home, v))
		c = append(c, h)
		if filepath.Base(filepath.Dir(h)) == "profiles" {
			roots = append(roots, filepath.Dir(filepath.Dir(h)))
		} else {
			roots = append(roots, h)
		}
	}
	for _, r := range roots {
		c = append(c, r)
		if ents, err := os.ReadDir(filepath.Join(r, "profiles")); err == nil {
			for _, e := range ents {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					c = append(c, filepath.Join(r, "profiles", e.Name()))
				}
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, h := range c {
		h = filepath.Clean(h)
		if seen[h] {
			continue
		}
		seen[h] = true
		if st, err := os.Stat(filepath.Join(h, "state.db")); err == nil && st.Mode().IsRegular() {
			out = append(out, h)
		}
	}
	return out
}

func (provider) Detect(env *core.Env) bool { return len(homes(env)) > 0 }

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cutoff := time.Time{}
	if !env.Now.IsZero() {
		cutoff = env.Now.Add(-lookback)
	}
	if !env.Since.IsZero() && (cutoff.IsZero() || env.Since.Before(cutoff)) {
		cutoff = env.Since
	}
	cutoff = cutoff.Truncate(time.Hour)

	res := &core.Result{}
	routes := map[string]*routeInfo{}
	includeAppServer := env.Options["include_codex_app_server"] == "true"
	var firstErr error
	for _, h := range homes(env) {
		if ctx.Err() != nil {
			return finish(res, routes), ctx.Err()
		}
		rows, err := readStore(ctx, filepath.Join(h, "state.db"), cutoff)
		if err != nil {
			kit.Logf(env, "hermes: skip unreadable session store")
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		auth := readHomeAuth(h, env.Home)
		for _, r := range rows {
			if !includeAppServer && ownedByCodex(r) {
				continue // the codex CLI logged these turns to ~/.codex; the codex provider counts them
			}
			ev, rt, ok := toEvent(r)
			if !ok {
				continue
			}
			ri := routes[rt.id]
			if ri == nil {
				ri = &rt
				routes[rt.id] = ri
			}
			ri.observe(r, auth)
			res.Events = append(res.Events, ev)
		}
	}
	res.Events = kit.FilterSince(&core.Env{Now: env.Now}, res.Events)
	if len(res.Events) == 0 && firstErr != nil {
		return finish(res, routes), firstErr
	}
	return finish(res, routes), nil
}

func finish(res *core.Result, routes map[string]*routeInfo) *core.Result {
	ids := make([]string, 0, len(routes))
	for k := range routes {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	for _, k := range ids {
		res.Accounts = append(res.Accounts, routes[k].account())
	}
	return res
}

// toEvent converts one usage row into an event plus its billing route.
func toEvent(r row) (core.UsageEvent, routeInfo, bool) {
	out, reasoning := kit.SplitReasoning(max(0, r.output), max(0, r.reasoning)) // Hermes' reasoning ⊂ output
	t := core.Tokens{Input: max(0, r.input), Output: out, CacheRead: max(0, r.cacheRead), CacheWrite: max(0, r.cacheWrite), Reasoning: reasoning}
	if t.Total() == 0 || r.at.IsZero() {
		return core.UsageEvent{}, routeInfo{}, false
	}
	model := strings.TrimSpace(r.model)
	if model == "" {
		model = "unknown"
	}
	reqs := int(r.calls)
	if reqs <= 0 {
		reqs = 1
	}
	recorded := r.actualCost
	if recorded <= 0 {
		recorded = r.estCost
	}
	provider, baseURL := r.route()
	rt := classify(provider, baseURL)
	project := r.repoRoot
	if project == "" {
		project = r.cwd
	}
	return core.UsageEvent{
		Provider:   id,
		AccountKey: rt.key(),
		Model:      model,
		Project:    core.ProjectName(project),
		Time:       r.at.UTC(),
		Source:     core.SourceLocalLog,
		Tokens:     t,
		Requests:   reqs,
		CostUSD:    kit.CostOf(pricingProvider(provider, baseURL), model, r.at, t, recorded),
		DedupeKey:  r.dedupeKey(),
	}, rt, true
}

// ownedByCodex reports whether a row's calls were served by the codex app-server runtime and
// are therefore also in the codex CLI's rollout logs, which Tally's codex provider reads.
// Exactly one owner per call: the codex provider, because its rollouts carry every model
// call with its own timestamp, while Hermes' app-server accounting stores only the last
// call's usage per turn (thread/tokenUsage/updated "last" overwrites). The signal is the
// session's stored codex thread id (immutable history), not the home's current config,
// which the user can toggle after the fact. Only main-loop rows on app-server-eligible
// routes qualify: aux calls (titles, compression, vision) always use Hermes' own client.
func ownedByCodex(r row) bool {
	if !r.codexThread || r.task != "" {
		return false
	}
	p, _ := r.route()
	switch providerID(p) {
	case "openai", "openai-codex", "custom":
		return true
	}
	return false
}

// pricingProvider maps a Hermes billing provider to the id Tally's pricing table knows.
func pricingProvider(provider, baseURL string) string {
	p := providerID(provider)
	switch {
	case claudeSubscriptionRoute(p, baseURL):
		return "anthropic"
	case p == "openrouter" || hostMatches(baseURL, "openrouter.ai"):
		return "openrouter"
	case p == "anthropic":
		return "anthropic"
	case p == "openai-codex" || p == "openai" || hostMatches(baseURL, "chatgpt.com"):
		return "openai"
	case p == "xai-oauth":
		return "xai"
	}
	return kit.PricingProvider(p, id)
}
