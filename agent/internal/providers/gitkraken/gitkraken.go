// Package gitkraken reports GitKraken AI weekly personal / organization credit usage
// from GET https://api.gitkraken.dev/v1/ai-tasks/usage with an account session access
// token (`tally keys set gitkraken` or GITKRAKEN_API_TOKEN; optional option org /
// GITKRAKEN_ORG_ID). Port of CodexBar Resources/Plugins/gitkraken.js.
package gitkraken

import (
	"context"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "gitkraken"

var apiURL = "https://api.gitkraken.dev/v1/ai-tasks/usage"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "GitKraken AI",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"GITKRAKEN_API_TOKEN"},
			Description: "GitKraken AI weekly personal and shared-pool credits",
			Docs:        "Copy the Bearer token from gitkraken.dev/account#ai-usage (DevTools → usage request): `tally keys set gitkraken`; optional option org",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	tok := idekit.BearerToken(idekit.Key(env))
	if tok == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	h := map[string]string{
		"Authorization":  idekit.Bearer(tok),
		"Client-Name":    "Tally",
		"Client-Version": "0.1.0",
	}
	if org := idekit.Opt(env, "org", "GITKRAKEN_ORG_ID"); org != "" {
		h["gk-org-id"] = org
	}
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiURL, Header: h}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

func quota(v any) (used, limit float64, ok bool) {
	m := idekit.Obj(v)
	u, ok1 := idekit.Num(m["used"])
	l, ok2 := idekit.Num(m["limit"])
	if !ok1 || !ok2 || u < 0 || (l < 0 && l != -1) {
		return 0, 0, false
	}
	return u, l, true
}

func parse(root map[string]any) (*core.Result, error) {
	if root["error"] != nil {
		return nil, idekit.Errf(id, "API returned an error")
	}
	data := idekit.Obj(root["data"])
	used, limit, ok := quota(data)
	if !ok {
		return nil, idekit.Errf(id, "unrecognized usage response")
	}
	reset := idekit.TimeP(data["resetsOn"])
	b := idekit.NewBuilder(id).Account("", "", "", core.BillingUnknown, nil)
	add := func(window, label string, u, l float64) {
		if l > 0 {
			b.Amount(window, label, "credits", u, l, reset)
		} else {
			b.Counter(window, label, "credits", u, reset)
		}
	}
	add("weekly", "Weekly personal", used, limit)
	if pu, pl, ok := quota(data["organization"]); ok {
		add("weekly_org", "Weekly shared pool", pu, pl)
	}
	return b.Result(), nil
}
