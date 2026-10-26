// Package raycast reports Raycast AI credits (remaining / total, renewal) from the
// unofficial website API GET https://www.raycast.com/frontend_api/current_user/ai_credits
// using a website session cookie (`tally keys set raycast` with a www.raycast.com Cookie
// header containing __raycast_session). Port of CodexBar Resources/Plugins/raycast.js.
package raycast

import (
	"context"
	"math"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "raycast"

var apiURL = "https://www.raycast.com/frontend_api/current_user/ai_credits"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Raycast",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "Raycast AI monthly credits",
			Docs:        "Sign in at www.raycast.com/settings, copy the Cookie header (needs __raycast_session): `tally keys set raycast`",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.FilterCookies(idekit.CookieHeader(idekit.Key(env), "__raycast_session"), "__raycast_session", "csrf_token")
	if idekit.CookieValue(cookie, "__raycast_session") == "" {
		return nil, idekit.Errf(id, "%v (need the __raycast_session cookie)", idekit.ErrNoCredential)
	}
	var root map[string]any
	err := idekit.JSON(ctx, env, idekit.Request{URL: apiURL, Header: map[string]string{
		"Cookie": cookie, "Origin": "https://www.raycast.com", "Referer": "https://www.raycast.com/settings",
		"User-Agent": idekit.BrowserUA,
	}}, &root)
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

var tiers = map[string]string{"pro": "Pro", "pro_plus": "Pro+", "max": "Max"}

func parse(root map[string]any) (*core.Result, error) {
	rem, okR := idekit.Num(root["remaining_balance_credits"])
	total, okT := idekit.Num(root["total_balance_credits"])
	if !okR && !okT {
		return nil, idekit.Errf(id, "no credit amounts in response")
	}
	tier := idekit.Str(idekit.Get(root, "funding_subscription", "tier"))
	plan := tiers[tier]
	if plan == "" && tier != "" {
		plan = idekit.TitleCase(tier)
	}
	billing := core.BillingUnknown
	if plan != "" {
		billing = core.BillingSubscription
	}
	b := idekit.NewBuilder(id).Account("", "", plan, billing, nil)
	reset := idekit.TimeP(root["next_credits_at"])
	if okR && okT && total > 0 {
		b.Amount("monthly", "AI credits", "credits", math.Max(0, total-rem), total, reset)
	} else if okR {
		b.Balance("credits", "AI credits left", "credits", rem, reset)
	}
	return b.Result(), nil
}
