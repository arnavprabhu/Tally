// Package opencodego implements the "opencodego" provider: OpenCode Go subscription usage.
//
//   - Local logs: `opencode-go` assistant rows from ~/.local/share/opencode/opencode.db
//     (recorded cost is authoritative).
//   - Limits: GET https://opencode.ai/zen/go/v1/usage (rolling 5h / weekly / monthly) with
//     the Go API key the OpenCode CLI already stored (credential table or auth.json
//     "opencode-go"), an active unexpired OpenCode OAuth login, or OPENCODE_API_KEY /
//     `tally keys set opencodego`.
package opencodego

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "opencodego"

var usageURL = "https://opencode.ai/zen/go/v1/usage"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "OpenCode Go",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth, core.KindAPIKey},
		EnvKeys:     []string{"OPENCODE_API_KEY"},
		DefaultOn:   true,
		Description: "OpenCode Go usage from local OpenCode history + 5h/weekly/monthly quota",
		Docs:        "Reads opencode-go rows in ~/.local/share/opencode/opencode.db; quota via the OpenCode CLI's stored Go key/login or OPENCODE_API_KEY",
	}
}

func dbPath(env *core.Env) string {
	if p := strings.TrimSpace(env.Options["db_path"]); p != "" {
		return kit.ExpandHome(env.Home, p)
	}
	return kit.OpenCodeDBPath(env.Home, "opencode", "OPENCODE_DB")
}

func authPath(env *core.Env) string {
	return filepath.Join(kit.DataHome(env.Home), "opencode", "auth.json")
}

func (provider) Detect(env *core.Env) bool {
	if env.APIKey() != "" {
		return true
	}
	// Only claim detection when there is Go evidence: a Go key in auth.json, an active Go
	// credential, or opencode-go rows in the local history (bounded quick query).
	if legacyToken(env) != "" {
		return true
	}
	return kit.OpenCodeHasGo(dbPath(env))
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error
	rows, err := kit.ScanOpenCodeDB(ctx, dbPath(env))
	if err != nil {
		errs = append(errs, err)
	}
	res.Events = kit.FilterSince(env, kit.OpenCodeEvents(id, rows, func(r kit.OpenCodeRow) bool {
		return r.ProviderID == "opencode-go"
	}))

	token, explicit := resolveToken(ctx, env)
	if token != "" {
		limits, err := fetchUsage(ctx, env, usageURL, token)
		switch {
		case err == nil && len(limits) > 0:
			res.Limits = limits
			res.Accounts = []core.Account{{Provider: id, PlanName: "OpenCode Go", BillingMode: core.BillingSubscription}}
		case err != nil && (explicit || len(res.Events) > 0):
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

// resolveToken: configured key first, then the CLI's own credential store. Never refreshes.
func resolveToken(ctx context.Context, env *core.Env) (string, bool) {
	if k := strings.TrimSpace(env.APIKey()); k != "" {
		return k, true
	}
	if creds, hasTable := kit.ReadOpenCodeCredentials(ctx, dbPath(env), "opencode-go", "opencode"); hasTable {
		for _, c := range creds {
			if c.Integration == "opencode" && c.Type != "oauth" {
				continue
			}
			if t := c.Token(env.Now); t != "" {
				return t, false
			}
		}
		// An existing v2 credential table means legacy auth.json entries are stale.
		return "", false
	}
	return legacyToken(env), false
}

func legacyToken(env *core.Env) string {
	var auth map[string]map[string]any
	if kit.ReadJSON(authPath(env), &auth) != nil {
		return ""
	}
	e := auth["opencode-go"]
	if e == nil || kit.Str(e["type"]) != "api" {
		return ""
	}
	return kit.Str(e["key"])
}

func fetchUsage(ctx context.Context, env *core.Env, url, token string) ([]core.Limit, error) {
	var body map[string]any
	err := kit.FetchJSON(ctx, env.HTTP, "GET", url, map[string]string{"Authorization": "Bearer " + token}, nil, &body)
	if err != nil {
		if kit.IsAuthError(err) {
			return nil, errors.New("opencodego: credentials rejected (log in again with `opencode auth login` or update the key)")
		}
		return nil, errors.New("opencodego: usage: " + err.Error())
	}
	return parseUsage(body, env), nil
}

func parseUsage(body map[string]any, env *core.Env) []core.Limit {
	usage := kit.Map(body["usage"])
	if usage == nil {
		return nil
	}
	// The public Go usage API reports percentages in 0…100 units.
	return kit.OpenCodeGoLimits(id, "", kit.Map(usage["rolling"]), kit.Map(usage["weekly"]), kit.Map(usage["monthly"]), env.Now, false)
}
