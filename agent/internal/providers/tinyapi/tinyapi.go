// Package tinyapi ports CodexBar's TinyApi plugin (browser-session only):
// GET tinyapi.rest/api/user/credits.
package tinyapi

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://tinyapi.rest"

// Provider is the registered TinyApi provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "tinyapi", Name: "TinyApi", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "TinyApi available credits",
		Docs:        gatewaykit.CookieDocs("tinyapi", "tinyapi.rest"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "tinyapi", "tinyapi.rest")
	if err != nil {
		return err
	}
	r.SetAccount("tinyapi:browser-session", "TinyApi (browser session)", "", core.BillingAPI)
	c := gatewaykit.NewClient(env, "TinyApi", map[string]string{"Cookie": cookie})
	var d struct {
		Success bool `json:"success"`
		Data    *struct {
			TotalAvailable *gatewaykit.Num `json:"totalAvailable"`
		} `json:"data"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/api/user/credits", nil, &d); err != nil {
		return err
	}
	if !d.Success || d.Data == nil || d.Data.TotalAvailable == nil {
		return fmt.Errorf("TinyApi: credits response is missing a valid available balance")
	}
	r.Balance("credits", "Available credits", d.Data.TotalAvailable.F(), "credits")
	return nil
}
