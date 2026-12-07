// Package factory implements the "factory" provider (Factory "Droid" CLI):
//
//   - Local logs: per-session token totals Droid keeps in
//     ~/.factory/sessions/<project>/<session>.settings.json (`tokenUsage`), attributed to the
//     session's last activity time (cwd from the session's .jsonl `session_start`).
//   - Limits: Factory billing APIs with a Factory API key (FACTORY_API_KEY, ~/.factory/.env or
//     `tally keys set factory`) or a pasted app.factory.ai Cookie header. Droid's own login is
//     stored encrypted with a Keychain key, so it is not read.
package factory

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "factory"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Droid (Factory)",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindAPIKey},
		EnvKeys:     []string{"FACTORY_API_KEY"},
		DefaultOn:   true,
		Description: "Factory Droid CLI session token totals + Factory plan limits",
		Docs:        "Reads ~/.factory/sessions/**/*.settings.json; limits via FACTORY_API_KEY, ~/.factory/.env or `tally keys set factory`",
	}
}

func factoryDir(env *core.Env) string {
	if v := strings.TrimSpace(env.Options["factory_dir"]); v != "" {
		return kit.ExpandHome(env.Home, v)
	}
	return filepath.Join(env.Home, ".factory")
}

func apiKey(env *core.Env) (string, bool) {
	if k := strings.TrimSpace(env.APIKey()); k != "" {
		return k, true
	}
	if k := kit.ReadDotEnv(filepath.Join(factoryDir(env), ".env"), "FACTORY_API_KEY"); k != "" {
		return k, false
	}
	return "", false
}

func (provider) Detect(env *core.Env) bool {
	if k, _ := apiKey(env); k != "" {
		return true
	}
	return kit.IsDir(filepath.Join(factoryDir(env), "sessions"))
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error
	res.Events = collectSessions(ctx, env, filepath.Join(factoryDir(env), "sessions"))
	if key, _ := apiKey(env); key != "" {
		acct, limits, err := fetchLimits(ctx, env, endpoints{api: "https://api.factory.ai", app: "https://app.factory.ai"}, key)
		if err != nil {
			errs = append(errs, err)
		} else {
			res.Accounts = append(res.Accounts, acct)
			res.Limits = limits
		}
	}
	return res, errors.Join(errs...)
}

func collectSessions(ctx context.Context, env *core.Env, root string) []core.UsageEvent {
	files := kit.WalkFiles(root, func(n string) bool { return strings.HasSuffix(n, ".settings.json") })
	sort.Strings(files)
	// Filter on whole hours: every session sharing a start-hour bucket must be
	// re-emitted together, or the (smaller) partial sum would be discarded by the
	// ledger's max merge and real growth lost.
	fenv := env
	if !env.Since.IsZero() {
		e := *env
		e.Since = env.Since.UTC().Truncate(time.Hour)
		fenv = &e
	}
	var out []core.UsageEvent
	for _, f := range files {
		if ctx.Err() != nil {
			break
		}
		evs, err := kit.CachedEvents(env, f, func() ([]core.UsageEvent, error) { return parseSession(f) })
		if err == nil {
			out = append(out, kit.FilterSince(fenv, evs)...)
		}
	}
	return out
}

type settings struct {
	Model      string         `json:"model"`
	TokenUsage map[string]any `json:"tokenUsage"`
}

func parseSession(settingsPath string) ([]core.UsageEvent, error) {
	var s settings
	if err := kit.ReadJSON(settingsPath, &s); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSuffix(filepath.Base(settingsPath), ".settings.json")
	// tokenUsage is a running per-session total, so it is booked at a stable time —
	// the session's first entry. Booking it at the (moving) last-activity time would
	// land partial-then-full totals in two different hour buckets across syncs, and
	// the ledger's per-hour max merge would count the session up to twice.
	cwd, first := sessionMeta(strings.TrimSuffix(settingsPath, ".settings.json") + ".jsonl")
	if first.IsZero() {
		if st, err := os.Stat(settingsPath); err == nil {
			first = st.ModTime().UTC()
		}
	}
	ev, ok := sessionEvent(s, sessionID, cwd, first)
	if !ok {
		return nil, nil
	}
	return []core.UsageEvent{ev}, nil
}

func sessionEvent(s settings, sessionID, cwd string, when time.Time) (core.UsageEvent, bool) {
	u := s.TokenUsage
	if u == nil || when.IsZero() {
		return core.UsageEvent{}, false
	}
	out, reas := kit.SplitReasoning(kit.IntOr(u["outputTokens"]), kit.IntOr(u["thinkingTokens"]))
	t := core.Tokens{
		Input:      kit.IntOr(u["inputTokens"]),
		Output:     out,
		Reasoning:  reas,
		CacheRead:  kit.IntOr(u["cacheReadTokens"]),
		CacheWrite: kit.IntOr(u["cacheCreationTokens"]),
	}
	if t.Total() == 0 {
		return core.UsageEvent{}, false
	}
	model := strings.TrimSpace(s.Model)
	if model == "" {
		model = "unknown"
	}
	return core.UsageEvent{
		Provider: id, Model: model, Project: core.ProjectName(cwd), Time: when,
		Source: core.SourceLocalLog, Tokens: t, Requests: 1,
		CostUSD: kit.CostOf(id, model, when, t, 0), DedupeKey: "factory:" + sessionID,
	}, true
}

// sessionMeta returns the session cwd and the earliest entry timestamp from a Droid .jsonl.
func sessionMeta(path string) (string, time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	cwd := ""
	var first time.Time
	for sc.Scan() {
		var o struct {
			Type      string `json:"type"`
			Cwd       string `json:"cwd"`
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal(sc.Bytes(), &o) != nil {
			continue
		}
		if o.Type == "session_start" && cwd == "" {
			cwd = o.Cwd
		}
		if t, ok := kit.ParseTime(o.Timestamp); ok && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	return cwd, first
}
