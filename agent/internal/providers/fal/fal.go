// Package fal ports CodexBar's fal plugin: GET /v1/account/billing?expand=credits.
package fal

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.fal.ai"

// Provider is the registered fal provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "fal", Name: "fal", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"FAL_KEY"}, DefaultOn: true,
		Description: "fal.ai prepaid credit balance",
		Docs:        "fal billing API; key with billing:usage:read (`tally keys set fal` or FAL_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "fal")
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "fal", map[string]string{"Authorization": "Key " + key})
	var data struct {
		Username string `json:"username"`
		Credits  *struct {
			CurrentBalance *gatewaykit.Num `json:"current_balance"`
			Currency       string          `json:"currency"`
		} `json:"credits"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v1/account/billing?expand=credits", nil, &data); err != nil {
		return err
	}
	if data.Username != "" {
		r.SetAccount("fal:user:"+data.Username, data.Username, "", core.BillingAPI)
	} else {
		r.SetKeyAccount(key, "", core.BillingAPI)
	}
	if data.Credits == nil || data.Credits.CurrentBalance == nil {
		return fmt.Errorf("fal: billing response has no credit balance")
	}
	unit := "usd"
	if data.Credits.Currency != "" && data.Credits.Currency != "USD" {
		unit = data.Credits.Currency
	}
	r.Balance("credits", "Credit balance", data.Credits.CurrentBalance.F(), unit)
	return nil
}
