// Package codex collects OpenAI Codex CLI usage from local rollout logs
// (~/.codex/sessions/**/rollout-*.jsonl + ~/.codex/archived_sessions, or $CODEX_HOME) and
// plan limits from the ChatGPT usage endpoint (read-only use of ~/.codex/auth.json) with a
// fallback to the latest rate_limits block in the logs.
package codex

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func init() { core.Register(&Provider{}) }

// Provider implements core.Provider for Codex.
type Provider struct{}

func (p *Provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "Codex",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth},
		DefaultOn:   true,
		Description: "OpenAI Codex CLI/app: tokens from local session logs, ChatGPT plan limits",
		Docs:        "Reads ~/.codex/sessions + archived_sessions (or $CODEX_HOME); limits via ~/.codex/auth.json (read-only). Options: codex_home, usage_api=false",
	}
}

// codexHomes returns the Codex home directories to scan (option, $CODEX_HOME, ~/.codex).
func codexHomes(env *core.Env) []string {
	var homes []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if strings.HasPrefix(p, "~/") {
			p = filepath.Join(env.Home, p[2:])
		}
		p = filepath.Clean(p)
		for _, h := range homes {
			if h == p {
				return
			}
		}
		homes = append(homes, p)
	}
	if env.Options != nil {
		for _, h := range strings.Split(env.Options["codex_home"], ",") {
			add(h)
		}
	}
	if len(homes) > 0 {
		return homes
	}
	if h := os.Getenv("CODEX_HOME"); h != "" {
		add(h) // an explicit CODEX_HOME stays isolated (CodexBar semantics)
		return homes
	}
	add(filepath.Join(env.Home, ".codex"))
	return homes
}

func (p *Provider) Detect(env *core.Env) bool {
	for _, h := range codexHomes(env) {
		for _, sub := range []string{"sessions", "archived_sessions", "auth.json"} {
			if _, err := os.Stat(filepath.Join(h, sub)); err == nil {
				return true
			}
		}
	}
	return false
}

// rolloutFiles lists rollout JSONL files under <home>/sessions (recursive) and
// <home>/archived_sessions. Compressed archives (*.jsonl.zst) are skipped: no zstd in stdlib.
func rolloutFiles(home string) []string {
	var out []string
	for _, sub := range []string{"sessions", "archived_sessions"} {
		root := filepath.Join(home, sub)
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() && path != root {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.HasSuffix(name, ".jsonl") && (strings.HasPrefix(name, "rollout-") || sub == "archived_sessions") {
				out = append(out, path)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var files []string
	var auth *authInfo
	var authHome string
	for _, h := range codexHomes(env) {
		files = append(files, rolloutFiles(h)...)
		if auth == nil {
			if a, err := readAuth(h, env.Now); err == nil {
				auth, authHome = a, h
			}
		}
	}

	var firstErr error
	var events []core.UsageEvent
	for _, f := range files {
		if ctx.Err() != nil {
			firstErr = ctx.Err()
			break
		}
		path := f
		evs, err := env.Cache.Events(path, func() ([]core.UsageEvent, error) { return parseRolloutFile(path) })
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			logf(env, "codex: skipping a rollout file: %v", err)
			continue
		}
		events = append(events, evs...)
	}
	events = finalizeKeys(events)

	defaultKey := ""
	if auth != nil && !auth.APIKeyMode {
		defaultKey = core.AccountKey(auth.rawAccountID())
	}
	for i := range events {
		if events[i].AccountKey == "" {
			events[i].AccountKey = defaultKey
		}
		if !env.Since.IsZero() && events[i].Time.Before(env.Since) {
			continue
		}
		res.Events = append(res.Events, events[i])
	}

	// Plan limits: live endpoint first (fresh), else newest rate_limits block in the logs.
	var snap *rateSnapshot
	if auth != nil && auth.AccessToken != "" && optBool(env, "usage_api", true) {
		s, err := fetchWham(ctx, env.HTTP, chatGPTUsageURL(authHome), auth.AccessToken, auth.AccountID, env.Now)
		if err != nil {
			logf(env, "codex: usage endpoint unavailable (%v); falling back to log rate limits", err)
		} else {
			snap = s
		}
	}
	if snap == nil || len(snap.Sets) == 0 {
		if s := latestLogRateLimits(files); s != nil {
			if snap != nil && snap.Credits != nil && s.Credits == nil {
				s.Credits = snap.Credits
			}
			snap = s
		}
	}
	fallbackPlan := ""
	if snap != nil {
		fallbackPlan = snap.Plan
	}
	if auth != nil {
		acct := auth.account(fallbackPlan)
		res.Accounts = append(res.Accounts, acct)
		res.Limits = snap.limits(acct.AccountKey, env.Now)
	} else if snap != nil {
		name, billing, price := planInfo(fallbackPlan)
		if name != "" {
			res.Accounts = append(res.Accounts, core.Account{Provider: providerID, PlanName: name, BillingMode: billing, PlanMonthlyUSD: price})
		}
		res.Limits = snap.limits("", env.Now)
	}
	return res, firstErr
}

// finalizeKeys resolves fork-family roots across files and rewrites legacy dedupe keys to
// "codex:tc:<root>\x1f<vectors>" so copied snapshots in child rollouts collapse onto the
// ancestor's identical snapshot.
func finalizeKeys(events []core.UsageEvent) []core.UsageEvent {
	parents := map[string]string{}
	type parsed struct{ root, leaf, parent, vec string }
	split := func(k string) (parsed, bool) {
		if !strings.HasPrefix(k, keyTC) {
			return parsed{}, false
		}
		parts := strings.SplitN(strings.TrimPrefix(k, keyTC), keySep, 4)
		if len(parts) != 4 {
			return parsed{}, false
		}
		return parsed{parts[0], parts[1], parts[2], parts[3]}, true
	}
	for _, e := range events {
		if pk, ok := split(e.DedupeKey); ok && pk.leaf != "" {
			if _, seen := parents[pk.leaf]; seen {
				continue
			}
			switch {
			case pk.parent != "" && pk.parent != pk.leaf:
				parents[pk.leaf] = pk.parent
			case pk.root != "" && pk.root != pk.leaf:
				parents[pk.leaf] = pk.root
			}
		}
	}
	for i := range events {
		if pk, ok := split(events[i].DedupeKey); ok {
			root := pk.root
			if root != "" {
				root = resolveRoot(root, parents)
			}
			events[i].DedupeKey = keyTC + root + keySep + pk.vec
		}
	}
	return events
}

func optBool(env *core.Env, key string, def bool) bool {
	if env.Options == nil {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(env.Options[key])) {
	case "0", "false", "no", "off":
		return false
	case "1", "true", "yes", "on":
		return true
	}
	return def
}

func logf(env *core.Env, format string, args ...any) {
	if env.Logf != nil {
		env.Logf(format, args...)
	}
}
