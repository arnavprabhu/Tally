// Package abliteration ports CodexBar's abliteration.ai plugin: GET /v1/credits.
package abliteration

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.abliteration.ai"

// Provider is the registered abliteration.ai provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "abliteration", Name: "abliteration.ai", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"ABLITERATION_API_KEY"}, DefaultOn: true,
		Description: "abliteration.ai credits used / purchased",
		Docs:        "abliteration.ai credits API (`tally keys set abliteration` or ABLITERATION_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "abliteration")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	c := gatewaykit.NewClient(env, "abliteration.ai", gatewaykit.Bearer(key))
	var data struct {
		Data *struct {
			TotalCredits *gatewaykit.Num `json:"total_credits"`
			TotalUsage   *gatewaykit.Num `json:"total_usage"`
		} `json:"data"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v1/credits", nil, &data); err != nil {
		return err
	}
	if data.Data == nil || data.Data.TotalCredits == nil || data.Data.TotalUsage == nil {
		return fmt.Errorf("abliteration.ai: unrecognized credits response")
	}
	r.Window("credits", "Credits used", data.Data.TotalUsage.F(), data.Data.TotalCredits.F(), "usd", nil)
	return nil
}
