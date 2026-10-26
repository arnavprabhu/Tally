// Package copilot implements the "copilot" provider:
//
//   - Local logs: GitHub Copilot CLI usage — ~/.copilot/session-store.db
//     (assistant_usage_events) and ~/.copilot/session-state/<id>/events.jsonl
//     (assistant.usage events; session.shutdown modelMetrics as a fallback).
//   - Limits: GET https://api.github.com/copilot_internal/user (premium interactions / chat
//     quota, plan) with a GitHub OAuth token already on disk (Copilot editor plugins'
//     ~/.config/github-copilot/{apps,hosts}.json, gh hosts.yml, Copilot CLI plaintext config),
//     COPILOT_GITHUB_TOKEN / GH_TOKEN / GITHUB_TOKEN or `tally keys set copilot`.
//     `gh auth token` (may touch the Keychain) is only run when env.Interactive.
package copilot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "copilot"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "GitHub Copilot",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth, core.KindAPIKey},
		EnvKeys:     []string{"COPILOT_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"},
		DefaultOn:   true,
		Description: "Copilot CLI token usage + Copilot premium-request/chat quota",
		Docs:        "Reads ~/.copilot session store/events; quota via a GitHub token from Copilot plugin files, gh, COPILOT_GITHUB_TOKEN or `tally keys set copilot`",
	}
}

func copilotDir(env *core.Env) string {
	if v := strings.TrimSpace(env.Options["copilot_dir"]); v != "" {
		return kit.ExpandHome(env.Home, v)
	}
	if v := strings.TrimSpace(os.Getenv("COPILOT_HOME")); v != "" {
		return kit.ExpandHome(env.Home, v)
	}
	return filepath.Join(env.Home, ".copilot")
}

func pluginDir(env *core.Env) string {
	return filepath.Join(kit.ConfigHome(env.Home), "github-copilot")
}

func (provider) Detect(env *core.Env) bool {
	d := copilotDir(env)
	return env.APIKey() != "" || kit.AnyExists(
		filepath.Join(d, "session-store.db"),
		filepath.Join(d, "session-state"),
		filepath.Join(pluginDir(env), "apps.json"),
		filepath.Join(pluginDir(env), "hosts.json"),
	)
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error
	evs, err := collectLogs(ctx, env, copilotDir(env))
	if err != nil {
		errs = append(errs, err)
	}
	res.Events = evs

	token, explicit := resolveToken(ctx, env)
	if token != "" {
		acct, limits, err := fetchQuota(ctx, env, apiBase(env), token)
		if err != nil {
			if explicit || !kit.IsAuthError(err) {
				errs = append(errs, err)
			} else {
				kit.Logf(env, "copilot: stored GitHub token rejected by Copilot API; skipping quota")
			}
		} else {
			res.Accounts = append(res.Accounts, acct)
			res.Limits = limits
		}
	}
	return res, errors.Join(errs...)
}

func apiBase(env *core.Env) string {
	host := strings.TrimSpace(env.Options["enterprise_host"])
	if host == "" {
		return "https://api.github.com"
	}
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
	host = strings.TrimSuffix(strings.SplitN(host, "/", 2)[0], ".")
	if !strings.HasPrefix(host, "api.") {
		host = "api." + host
	}
	return "https://" + host
}
