// Package sailresearch ports CodexBar's Sail Research plugin:
// GET /v2/usage/summary?range=30d (balance + rolling 30-day spend).
package sailresearch

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.sailresearch.com"

// Provider is the registered Sail Research provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "sailresearch", Name: "Sail Research", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"SAIL_API_KEY"}, DefaultOn: true,
		Description: "Sail Research credit balance and 30-day spend",
		Docs:        "Sail Research usage summary API (`tally keys set sailresearch` or SAIL_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "sailresearch")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	c := gatewaykit.NewClient(env, "Sail Research", gatewaykit.Bearer(key))
	var d struct {
		Object             string          `json:"object"`
		Available          bool            `json:"available"`
		HasMetronome       bool            `json:"has_metronome_customer"`
		BalanceUnavailable bool            `json:"balance_unavailable"`
		Balance            *gatewaykit.Num `json:"balance"`      // cents
		PeriodSpend        *gatewaykit.Num `json:"period_spend"` // cents
		EffectiveRange     string          `json:"effective_range"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v2/usage/summary?range=30d", nil, &d); err != nil {
		return err
	}
	if d.Object != "usage.summary" {
		return fmt.Errorf("Sail Research: unrecognized billing summary")
	}
	if !d.Available {
		return fmt.Errorf("Sail Research: billing data is unavailable")
	}
	if !d.HasMetronome {
		return fmt.Errorf("Sail Research: organization has no billing account")
	}
	if !d.BalanceUnavailable && d.Balance != nil {
		r.Balance("credits", "Credit balance", d.Balance.F()/100, "usd")
	}
	if d.PeriodSpend != nil {
		// Rolling-window spend cannot be hour-bucketed; report it as a spend window.
		label := map[string]string{"30d": "Last 30 days spend", "period": "Billing-period spend", "7d": "Last 7 days spend"}[d.EffectiveRange]
		if label == "" {
			label = "Spend (" + d.EffectiveRange + ")"
		}
		r.AddLimit(core.Limit{Window: "spend_30d", Label: label, Used: core.F64(d.PeriodSpend.F() / 100), Unit: "usd"})
	}
	return nil
}
