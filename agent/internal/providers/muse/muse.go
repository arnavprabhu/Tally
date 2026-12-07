// Package muse reports Muse Code (Meta) usage:
//   - per-turn token usage from the Muse CLI's local session logs
//     (~/.local/share/muse/sessions/YYYY/MM/DD/<session>/session.jsonl; MUSE_SESSIONS_DIR);
//   - subscription 5-hour / weekly limits from POST https://api.meta.ai/muse-code/key using
//     the CLI's device-code `dca:` token: inline in ~/.config/muse/auth.json, `tally keys
//     set muse`, or (interactive `tally sync` on macOS only) the CLI's Keychain item.
//
// Port of CodexBar Providers/Muse + Resources/Plugins/muse.js.
package muse

import (
	"bufio"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "muse"

var keyURL = "https://api.meta.ai/muse-code/key"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Muse Code",
			Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth},
			DefaultOn:   true,
			Description: "Muse Code token usage from local session logs + subscription 5h/weekly limits",
			Docs:        "Reads ~/.local/share/muse/sessions logs; limits use the `muse login` token (~/.config/muse/auth.json) or `tally keys set muse` (dca:… token)",
		},
		DetectFn: func(env *core.Env) bool {
			return idekit.HasKey(env) || idekit.AnyExists(sessionsRoot(env), authPath(env))
		},
		CollectFn: collect,
	})
}

func sessionsRoot(env *core.Env) string {
	if v := strings.TrimSpace(os.Getenv("MUSE_SESSIONS_DIR")); v != "" {
		return v
	}
	return filepath.Join(idekit.DataHome(env), "muse", "sessions")
}

func authPath(env *core.Env) string {
	if v := strings.TrimSpace(os.Getenv("MUSE_AUTH_PATH")); v != "" {
		return v
	}
	return filepath.Join(idekit.ConfigHome(env), "muse", "auth.json")
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	events, logErr := scanLogs(ctx, env)
	res.Events = events

	tok, authErr := deviceToken(ctx, env)
	if tok != "" {
		lim, err := fetchLimits(ctx, env, tok)
		if err != nil {
			authErr = err
		} else {
			res.Accounts = lim.Accounts
			res.Limits = lim.Limits
			// attribute local usage to the logged-in account
			if len(lim.Accounts) > 0 {
				for i := range res.Events {
					res.Events[i].AccountKey = lim.Accounts[0].AccountKey
				}
			}
		}
	}
	switch {
	case logErr != nil && len(res.Events) == 0 && len(res.Limits) == 0:
		return res, idekit.Errf(id, "%v", logErr)
	case authErr != nil && tok != "":
		return res, idekit.Errf(id, "limits: %v", authErr)
	}
	return res, nil
}

/* ───────── local session logs ───────── */

func scanLogs(ctx context.Context, env *core.Env) ([]core.UsageEvent, error) {
	root := sessionsRoot(env)
	if !idekit.Exists(root) {
		return nil, nil
	}
	since := env.Since
	var out []core.UsageEvent
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() || d.Name() != "session.jsonl" {
			return nil
		}
		if !since.IsZero() {
			if st, err := d.Info(); err == nil && st.ModTime().Before(since) {
				return nil
			}
		}
		parse := func() ([]core.UsageEvent, error) { return parseFile(path) }
		var evs []core.UsageEvent
		if env.Cache != nil {
			evs, err = env.Cache.Events(path, parse)
		} else {
			evs, err = parse()
		}
		if err != nil {
			idekit.Logf(env, "muse: skipping a session log: %v", err)
			return nil
		}
		for _, e := range evs {
			if since.IsZero() || !e.Time.Before(since) {
				out = append(out, e)
			}
		}
		return nil
	})
	return out, err
}

func parseFile(path string) ([]core.UsageEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []core.UsageEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !strings.Contains(string(line), "_tokens") {
			continue
		}
		if e, ok := parseLine(line); ok {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

var countedKinds = map[string]bool{"model_completed": true, "automated_review_completed": true}

func intField(m map[string]any, k string) (int64, bool) {
	v, ok := m[k]
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	if !ok || f < 0 {
		return 0, false
	}
	return int64(f), true
}

// parseLine converts one runtime.session event into a UsageEvent. Muse reports cache
// counters as subsets of input and reasoning as a subset of output; Tally's buckets are
// disjoint, so input/output are reduced accordingly (Total() == input+output).
func parseLine(line []byte) (core.UsageEvent, bool) {
	var obj map[string]any
	if json.Unmarshal(line, &obj) != nil {
		return core.UsageEvent{}, false
	}
	if v, _ := intField(obj, "schema_version"); v != 1 || idekit.Str(obj["record_type"]) != "event" ||
		idekit.Str(obj["payload_type"]) != "runtime.session" {
		return core.UsageEvent{}, false
	}
	ev := idekit.Obj(idekit.Get(obj, "payload", "event"))
	if !countedKinds[idekit.Str(ev["kind"])] {
		return core.UsageEvent{}, false
	}
	usage := idekit.Obj(ev["usage"])
	eid := idekit.Str(obj["id"])
	rec, ok1 := intField(obj, "recorded_at")
	in, ok2 := intField(usage, "input_tokens")
	out, ok3 := intField(usage, "output_tokens")
	if usage == nil || eid == "" || !ok1 || rec <= 0 || !ok2 || !ok3 {
		return core.UsageEvent{}, false
	}
	var cacheRead int64
	for _, k := range []string{"cache_read_tokens", "cached_input_tokens", "cached_tokens"} {
		if v, ok := intField(usage, k); ok && v > cacheRead {
			cacheRead = v
		}
	}
	cacheWrite, _ := intField(usage, "cache_write_tokens")
	reasoning, _ := intField(usage, "reasoning_tokens")
	if cacheRead+cacheWrite > in || reasoning > out {
		return core.UsageEvent{}, false
	}
	model := idekit.Str(ev["model"])
	if model == "" {
		model = idekit.Str(idekit.Get(ev, "model", "model_id"))
	}
	if model == "" {
		model = "unknown"
	}
	t := core.Tokens{Input: in - cacheRead - cacheWrite, Output: out - reasoning, CacheRead: cacheRead, CacheWrite: cacheWrite, Reasoning: reasoning}
	at := time.UnixMicro(rec).UTC()
	return core.UsageEvent{
		Provider: id, Model: model, Time: at, Source: core.SourceLocalLog,
		Tokens: t, Requests: 1, CostUSD: pricing.CostAt(id, model, at, t), DedupeKey: eid,
	}, true
}

/* ───────── subscription limits ───────── */

func deviceToken(ctx context.Context, env *core.Env) (string, error) {
	if k := idekit.BearerToken(idekit.Key(env)); k != "" {
		return k, nil
	}
	if data, err := os.ReadFile(authPath(env)); err == nil {
		var a struct {
			Providers struct {
				Meta struct {
					Mechanism   string `json:"mechanism"`
					AccessToken string `json:"access_token"`
				} `json:"meta"`
			} `json:"providers"`
		}
		if json.Unmarshal(data, &a) == nil {
			if t := strings.TrimSpace(a.Providers.Meta.AccessToken); t != "" {
				return t, nil
			}
		}
	}
	_, secret, err := idekit.KeychainItem(ctx, env, "generic", "ai.meta.dev.credentials", "meta")
	if err != nil {
		return "", err
	}
	var p struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal([]byte(secret), &p) == nil && p.AccessToken != "" {
		return p.AccessToken, nil
	}
	return strings.TrimSpace(secret), nil
}

func fetchLimits(ctx context.Context, env *core.Env, tok string) (*core.Result, error) {
	if !strings.HasPrefix(tok, "dca:") {
		return nil, idekit.Errf(id, "Muse Code needs the device-code (dca:) login token; run `muse login`")
	}
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: keyURL, Body: map[string]any{},
		Header: map[string]string{"Authorization": "Bearer " + tok, "x-api-version": "1.0.0", "User-Agent": "Tally"}}, &root); err != nil {
		return nil, err
	}
	return parseKey(root)
}

func parseKey(root map[string]any) (*core.Result, error) {
	if idekit.Bool(root["require_payment"]) {
		return nil, idekit.Errf(id, "Muse Code requires a payment method")
	}
	email := idekit.Str(root["user_email"])
	plan := idekit.Str(root["subs_tier_name"])
	if !idekit.Bool(root["is_subs_active"]) {
		b := idekit.NewBuilder(id).Account(email, email, "Pay as you go", core.BillingAPI, nil)
		return b.Result(), nil
	}
	b := idekit.NewBuilder(id).Account(email, email, plan, core.BillingSubscription, nil)
	usage := idekit.Obj(root["subs_usage"])
	reset := func(v any) *time.Time {
		f, ok := idekit.Num(v)
		if !ok || f <= 0 || f > 64092211200 {
			return nil
		}
		return idekit.TimePtr(time.Unix(int64(f), 0).UTC())
	}
	if w := idekit.Obj(usage["window"]); w != nil {
		if p, ok := idekit.Num(w["used_percent"]); ok {
			b.Pct("session", "5-hour", p, reset(w["resets_at"]))
		}
	}
	if w := idekit.Obj(usage["weekly"]); w != nil {
		if p, ok := idekit.Num(w["used_percent"]); ok {
			b.Pct("weekly", "Weekly", p, reset(w["resets_at"]))
		}
	}
	return b.Result(), nil
}
