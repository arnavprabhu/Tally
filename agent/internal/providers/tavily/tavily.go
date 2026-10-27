// Package tavily ports CodexBar's Tavily plugin: GET /usage (plan + key credits).
package tavily

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.tavily.com"

// Provider is the registered Tavily provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "tavily", Name: "Tavily", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"TAVILY_API_KEY"}, DefaultOn: true,
		Description: "Tavily plan / API-key / pay-as-you-go credit usage",
		Docs:        "Tavily /usage API, max 10 req per 10 min (`tally keys set tavily` or TAVILY_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "tavily")
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Tavily", gatewaykit.Bearer(key))
	var d struct {
		Account *struct {
			CurrentPlan string          `json:"current_plan"`
			PlanUsage   *gatewaykit.Num `json:"plan_usage"`
			PlanLimit   *gatewaykit.Num `json:"plan_limit"`
			PaygoUsage  *gatewaykit.Num `json:"paygo_usage"`
			PaygoLimit  *gatewaykit.Num `json:"paygo_limit"`
		} `json:"account"`
		Key *struct {
			Usage *gatewaykit.Num `json:"usage"`
			Limit *gatewaykit.Num `json:"limit"`
		} `json:"key"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/usage", nil, &d); err != nil {
		return err
	}
	if d.Account == nil || d.Key == nil {
		return fmt.Errorf("Tavily: unrecognized credit usage response")
	}
	r.SetKeyAccount(key, d.Account.CurrentPlan, core.BillingAPI)
	a := d.Account
	if a.PlanLimit != nil {
		r.Window("monthly", "Plan credits", a.PlanUsage.F(), a.PlanLimit.F(), "credits", nil)
	}
	if d.Key.Limit != nil && d.Key.Limit.F() > 0 {
		r.Window("key", "API key credits", d.Key.Usage.F(), d.Key.Limit.F(), "credits", nil)
	}
	if a.PaygoLimit != nil && a.PaygoLimit.F() > 0 {
		r.Window("paygo", "Pay as you go credits", a.PaygoUsage.F(), a.PaygoLimit.F(), "credits", nil)
	}
	return nil
}
