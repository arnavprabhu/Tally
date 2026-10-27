// Package sofya ports CodexBar's Sofya plugin: GET /v1/auth/me (credit balances).
package sofya

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://sofya.co"

// Provider is the registered Sofya provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "sofya", Name: "Sofya", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"SOFYA_API_KEY"}, DefaultOn: true,
		Description: "Sofya account credits",
		Docs:        "Sofya /v1/auth/me (`tally keys set sofya` or SOFYA_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "sofya")
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Sofya", gatewaykit.Bearer(key))
	var data struct {
		Email            string          `json:"email"`
		ID               gatewaykit.Str  `json:"id"`
		Credits          *gatewaykit.Num `json:"credits"`
		PlanCredits      *gatewaykit.Num `json:"plan_credits"`
		PurchasedCredits *gatewaykit.Num `json:"purchased_credits"`
		IsFreeTier       *bool           `json:"is_free_tier"`
		CreditsResetAt   string          `json:"credits_reset_at"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v1/auth/me", nil, &data); err != nil {
		return err
	}
	plan := ""
	if data.IsFreeTier != nil {
		plan = map[bool]string{true: "Free tier", false: "Pay as you go"}[*data.IsFreeTier]
	}
	switch {
	case data.Email != "":
		r.SetAccount(data.Email, data.Email, plan, core.BillingAPI)
	case data.ID != "":
		r.SetAccount("sofya:"+data.ID.String(), "", plan, core.BillingAPI)
	default:
		r.SetKeyAccount(key, plan, core.BillingAPI)
	}
	if data.Credits == nil && data.PlanCredits == nil && data.PurchasedCredits == nil {
		return fmt.Errorf("Sofya: unrecognized account credit response")
	}
	if data.Credits != nil {
		r.Balance("credits", "Available credits", data.Credits.F(), "credits")
	}
	if data.PlanCredits != nil {
		l := core.Limit{Window: "plan_credits", Label: "Plan credits remaining", Limit: core.F64(data.PlanCredits.F()), Unit: "credits"}
		if data.IsFreeTier != nil && *data.IsFreeTier {
			l.ResetsAt = gatewaykit.ParseTimePtr(data.CreditsResetAt)
		}
		r.AddLimit(l)
	}
	if data.PurchasedCredits != nil {
		r.Balance("purchased_credits", "Purchased credits remaining", data.PurchasedCredits.F(), "credits")
	}
	return nil
}
