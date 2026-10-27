// Package xapi ports CodexBar's X API plugin (browser-session only):
// console.x.com /api/me → /api/accounts/{id}/credits (prepaid dollar balance).
package xapi

import (
	"context"
	"fmt"
	"regexp"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://console.x.com"

// Provider is the registered X API provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "xapi", Name: "X API", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "X (Twitter) API prepaid credit balance",
		Docs:        gatewaykit.CookieDocs("xapi", "console.x.com (needs auth_token and ct0)"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "xapi", "console.x.com")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	h := map[string]string{"Cookie": cookie}
	if ct0 := gatewaykit.CookieValue(cookie, "ct0"); ct0 != "" {
		h["X-CSRF-Token"] = ct0
	}
	c := gatewaykit.NewClient(env, "X API", h)
	var me struct {
		Account struct {
			ID gatewaykit.Str `json:"id"`
		} `json:"account"`
	}
	if err := c.GetJSON(ctx, base+"/api/me", nil, &me); err != nil {
		r.SetAccount("xapi:browser-session", "X API (browser session)", "", core.BillingAPI)
		return err
	}
	id := me.Account.ID.String()
	if !idRe.MatchString(id) {
		r.SetAccount("xapi:browser-session", "X API (browser session)", "", core.BillingAPI)
		return fmt.Errorf("X API: unrecognized account")
	}
	r.SetAccount("xapi:account:"+id, "X API account "+id, "", core.BillingAPI)
	var cr struct {
		Credits *struct {
			Balance *gatewaykit.Num `json:"balance"`
		} `json:"credits"`
		FreeCredits *struct {
			Balance *gatewaykit.Num `json:"balance"`
		} `json:"freeCredits"`
	}
	if err := c.GetJSON(ctx, base+"/api/accounts/"+id+"/credits", nil, &cr); err != nil {
		return err
	}
	if cr.Credits == nil || cr.Credits.Balance == nil {
		return fmt.Errorf("X API: unrecognized dollar balance")
	}
	bal := cr.Credits.Balance.F()
	if cr.FreeCredits != nil {
		bal += cr.FreeCredits.Balance.F()
	}
	r.Balance("credits", "Credit balance", bal, "usd")
	return nil
}
