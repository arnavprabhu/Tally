// Package zoommate reports ZoomMate (Zoom AI) credit usage against the budget cap from
// GET https://ai.zoom.us/ai-computer/api/v1/credits/status. Credential (`tally keys set
// zoommate`): a cURL capture of that request (its Authorization header is used), a bare
// bearer token, or a zoom.us Cookie header — cookies are exchanged for a short-lived
// bearer via the web app's own login bootstrap endpoint (not stored).
// Port of CodexBar Resources/Plugins/zoommate.js.
package zoommate

import (
	"context"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "zoommate"

var apiBase = "https://ai.zoom.us/ai-computer/api/v1"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "ZoomMate",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "ZoomMate AI credits vs. budget cap",
			Docs:        "zoommate.zoom.us → DevTools → credits/status request → Copy as cURL (or the zoom.us Cookie header): `tally keys set zoommate`",
		},
		CollectFn: collect,
	})
}

func headers() map[string]string {
	return map[string]string{
		"Accept": "application/json, text/plain, */*", "User-Agent": idekit.BrowserUA,
		"Origin": "https://zoommate.zoom.us", "Referer": "https://zoommate.zoom.us",
		"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-site",
	}
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	if raw == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	h := headers()
	token, email := "", ""
	if ch := idekit.CurlHeaders(raw); ch != nil {
		token = idekit.BearerToken(ch["authorization"])
		if c := ch["cookie"]; c != "" {
			h["Cookie"] = c
		}
	} else if !idekit.LooksLikeCookie(raw) {
		token = idekit.BearerToken(raw)
	} else {
		h["Cookie"] = idekit.CookieHeader(raw, "")
	}
	if token == "" {
		if h["Cookie"] == "" {
			return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
		}
		var login map[string]any
		if err := idekit.JSON(ctx, env, idekit.Request{URL: apiBase + "/login/?continue=https%3A%2F%2Fzoommate.zoom.us%2F", Header: h}, &login); err != nil {
			return nil, idekit.Errf(id, "login bootstrap: %v", err)
		}
		data := idekit.Obj(login["data"])
		token = idekit.Str(data["nak"])
		email = idekit.Str(idekit.Get(data, "user_profile", "email"))
		if token == "" {
			return nil, idekit.Errf(id, "session cookies rejected (no token minted)")
		}
	}
	h["Authorization"] = idekit.Bearer(token)
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiBase + "/credits/status", Header: h}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root, email)
}

func parse(root map[string]any, email string) (*core.Result, error) {
	st := idekit.Obj(idekit.Get(root, "data", "credit_status"))
	if st == nil {
		return nil, idekit.Errf(id, "missing credit_status object")
	}
	cap := idekit.NumOr(st["budget_cap"], 0)
	used := idekit.NumOr(st["used_credit"], 0)
	b := idekit.NewBuilder(id).Account(strings.ToLower(email), email, "", core.BillingUnknown, nil)
	if idekit.Bool(st["is_unlimited"]) || cap <= 0 {
		b.Counter("credits", "Credits (unlimited)", "credits", used, nil)
	} else {
		var reset any
		if e, ok := idekit.Num(st["cycle_end_date"]); ok && e > 0 {
			reset = e
		}
		b.Amount("credits", "Credits", "credits", used, cap, idekit.TimeP(reset))
	}
	return b.Result(), nil
}
