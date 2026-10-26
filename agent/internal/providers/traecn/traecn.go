// Package traecn reports Trae CN (ByteDance, trae.cn) credit usage by exchanging the
// dashboard session cookie for a short-lived token (GetUserToken) and reading the
// entitlement summary. Credential: `tally keys set traecn` with the Cookie header from a
// signed-in api.trae.cn / www.trae.cn request. The exchanged token is never stored.
// Port of CodexBar Resources/Plugins/traecn.js.
package traecn

import (
	"context"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "traecn"

var apiBase = "https://api.trae.cn"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Trae CN",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "Trae CN credit usage",
			Docs:        "Sign in at www.trae.cn, DevTools → a request to api.trae.cn → copy the Cookie header: `tally keys set traecn`",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.CookieHeader(idekit.Key(env), "")
	if cookie == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	h := map[string]string{"Cookie": cookie, "Origin": "https://www.trae.cn", "Referer": "https://www.trae.cn/"}
	var tokResp map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: apiBase + "/cloudide/api/v3/common/GetUserToken", Header: h, Body: map[string]any{}}, &tokResp); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	tok := idekit.Str(idekit.Get(tokResp, "Result", "Token"))
	if tok == "" {
		return nil, idekit.Errf(id, "session rejected (no token); sign in to trae.cn again")
	}
	h2 := map[string]string{"Cookie": cookie, "Origin": h["Origin"], "Referer": h["Referer"], "Authorization": "Cloud-IDE-JWT " + tok}
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: apiBase + "/trae/api/v2/pay/user_current_entitlement_list", Header: h2,
		Body: map[string]any{"require_usage": true, "full_data": true}}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

func parse(root map[string]any) (*core.Result, error) {
	if n, _ := idekit.Num(root["code"]); n == 1001 {
		return nil, idekit.Errf(id, "session expired")
	}
	sum := idekit.Obj(root["usage_summary"])
	total, ok1 := idekit.Num(sum["total_amount"])
	used, ok2 := idekit.Num(sum["consumed_amount"])
	if !idekit.Bool(root["is_credits_billing"]) || !ok1 || !ok2 || total < 0 || used < 0 {
		return nil, idekit.Errf(id, "usage response format changed")
	}
	plan := ""
	for _, p := range idekit.Arr(root["user_entitlement_pack_list"]) {
		m := idekit.Obj(p)
		gt, _ := idekit.Num(m["group_type"])
		st, hasSt := idekit.Num(m["status"])
		if m != nil && gt == 0 && (!hasSt || st == 1) {
			plan = idekit.Str(m["display_desc"])
			break
		}
	}
	billing := core.BillingUnknown
	if plan != "" {
		billing = core.BillingSubscription
	}
	b := idekit.NewBuilder(id).Account("", "", plan, billing, nil)
	b.Amount("credits", "Credits", "credits", used, total, nil)
	return b.Result(), nil
}
