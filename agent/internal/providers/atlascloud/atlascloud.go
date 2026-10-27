// Package atlascloud ports CodexBar's Atlas Cloud plugin: GET /public/v1/balance.
package atlascloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.atlascloud.ai"

// Provider is the registered Atlas Cloud provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "atlascloud", Name: "Atlas Cloud", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"ATLASCLOUD_API_KEY"}, DefaultOn: true,
		Description: "Atlas Cloud USD account balance",
		Docs:        "Atlas Cloud balance API (`tally keys set atlascloud` or ATLASCLOUD_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "atlascloud")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	c := gatewaykit.NewClient(env, "Atlas Cloud", gatewaykit.Bearer(key))
	var data struct {
		Object    string `json:"object"`
		Scope     string `json:"scope"`
		Available struct {
			Value    *gatewaykit.Num `json:"value"`
			Currency string          `json:"currency"`
		} `json:"available"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/public/v1/balance", nil, &data); err != nil {
		return err
	}
	if data.Object != "balance" || data.Available.Value == nil || !strings.EqualFold(data.Available.Currency, "usd") {
		return fmt.Errorf("Atlas Cloud: unrecognized USD account balance")
	}
	r.Balance("credits", "Available balance", data.Available.Value.F(), "usd")
	return nil
}
