// Package codebuff reports Codebuff credit balance/usage and the weekly rate limit.
// Credentials: `tally keys set codebuff` / CODEBUFF_API_KEY (credit balance only), or the
// session token the official CLI stores after `codebuff login` in
// ~/.config/manicode/credentials.json (also enables subscription + weekly limit).
// Port of CodexBar Providers/Codebuff.
package codebuff

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "codebuff"

var apiBase = "https://www.codebuff.com"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Codebuff",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			EnvKeys:     []string{"CODEBUFF_API_KEY"},
			DefaultOn:   true,
			Description: "Codebuff credit balance and weekly rate limit",
			Docs:        "Uses `codebuff login` (~/.config/manicode/credentials.json) or `tally keys set codebuff` / CODEBUFF_API_KEY",
		},
		DetectFn:  func(env *core.Env) bool { return idekit.HasKey(env) || fileToken(env) != "" },
		CollectFn: collect,
	})
}

func credPath(env *core.Env) string {
	return filepath.Join(idekit.ConfigHome(env), "manicode", "credentials.json")
}

func fileToken(env *core.Env) string {
	data, err := os.ReadFile(credPath(env))
	if err != nil {
		return ""
	}
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return ""
	}
	if t := idekit.Str(idekit.Get(root, "default", "authToken")); t != "" {
		return t
	}
	return idekit.Str(root["authToken"])
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	base := apiBase
	if u := idekit.Opt(env, "api_url", "CODEBUFF_API_URL"); u != "" {
		// The override receives the Codebuff token: only codebuff.com hosts (or loopback).
		if err := safehttp.CheckOverride(u, apiBase); err != nil {
			return nil, idekit.Errf(id, "api_url: %v", err)
		}
		base = u
	}
	tok, session := idekit.Key(env), false
	if tok == "" {
		tok, session = fileToken(env), true
	}
	if tok == "" {
		return nil, idekit.Errf(id, "%v (run `codebuff login` or `tally keys set codebuff`)", idekit.ErrNoCredential)
	}
	h := map[string]string{"Authorization": idekit.Bearer(tok)}
	var usage map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: base + "/api/v1/usage", Header: h,
		Body: map[string]any{"fingerprintId": "tally-usage"}}, &usage); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	var sub map[string]any
	if session {
		_ = idekit.JSON(ctx, env, idekit.Request{URL: base + "/api/user/subscription", Header: h}, &sub)
	}
	return parse(usage, sub), nil
}

func parse(usage, sub map[string]any) *core.Result {
	used, okU := idekit.FirstNum(usage, "usage", "used")
	total, okT := idekit.FirstNum(usage, "quota", "limit")
	remaining, okR := idekit.FirstNum(usage, "remainingBalance", "remaining")
	reset := idekit.TimeP(usage["next_quota_reset"])

	s := idekit.Obj(sub["subscription"])
	tier := idekit.FirstStr(s, "displayName")
	if tier == "" {
		tier = idekit.FirstStr(sub, "displayName")
	}
	if tier == "" {
		tier = idekit.FirstStr(s, "tier")
	}
	if tier == "" {
		tier = idekit.FirstStr(sub, "tier")
	}
	email := idekit.Str(sub["email"])
	if email == "" {
		email = idekit.Str(idekit.Get(sub, "user", "email"))
	}
	billing := core.BillingUnknown
	if tier != "" {
		billing = core.BillingSubscription
	}
	b := idekit.NewBuilder(id).Account(email, email, idekit.TitleCase(tier), billing, nil)
	switch {
	case okU && okT && total > 0:
		b.Amount("credits", "Credits", "credits", used, total, reset)
	case okR && okT && total > 0:
		b.Amount("credits", "Credits", "credits", math.Max(0, total-remaining), total, reset)
	case okR:
		b.Balance("credits", "Credit balance", "credits", remaining, reset)
	}
	rl := idekit.Obj(sub["rateLimit"])
	wu, ok1 := idekit.FirstNum(rl, "weeklyUsed", "used")
	wl, ok2 := idekit.FirstNum(rl, "weeklyLimit", "limit")
	if ok1 && ok2 && wl > 0 {
		b.Amount("weekly", "Weekly rate limit", "credits", wu, wl, idekit.TimeP(rl["weeklyResetsAt"]))
	}
	return b.Result()
}
