// Package linkup ports CodexBar's Linkup plugin: GET /v1/credits/balance.
package linkup

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.linkup.so"

// Provider is the registered Linkup provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "linkup", Name: "Linkup", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"LINKUP_API_KEY"}, DefaultOn: true,
		Description: "Linkup search API credit balance",
		Docs:        "Linkup credits API (`tally keys set linkup` or LINKUP_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "linkup")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	c := gatewaykit.NewClient(env, "Linkup", gatewaykit.Bearer(key))
	var data struct {
		Balance *gatewaykit.Num `json:"balance"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v1/credits/balance", nil, &data); err != nil {
		return err
	}
	if data.Balance == nil {
		return fmt.Errorf("Linkup: unrecognized credit balance")
	}
	r.Balance("credits", "Credit balance", data.Balance.F(), "usd")
	return nil
}
