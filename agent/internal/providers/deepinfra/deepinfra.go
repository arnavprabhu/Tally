// Package deepinfra ports CodexBar's DeepInfra provider (Resources/Plugins/deepinfra.js):
// account balance / owed amount and the billing-cycle spending limit from
// /payment/checklist, and current-month spend from /payment/usage.
package deepinfra

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "deepinfra"

var base = "https://api.deepinfra.com/payment/"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "DeepInfra",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"DEEPINFRA_API_KEY", "DEEPINFRA_TOKEN"},
			DefaultOn:   true,
			Description: "DeepInfra balance, billing-cycle limit and month-to-date spend",
			Docs:        "tally keys set deepinfra (DeepInfra API token)",
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "DeepInfra", apikit.Bearer(key))
	var checklist struct {
		Recent        *float64 `json:"recent"`
		StripeBalance *float64 `json:"stripe_balance"`
		Limit         *float64 `json:"limit"`
		Suspended     bool     `json:"suspended"`
		SuspendReason string   `json:"suspend_reason"`
	}
	if err := c.GetJSON(ctx, base+"checklist?compute_owed=true", nil, &checklist); err != nil {
		if apikit.IsStatus(err, 403) {
			return fmt.Errorf("deepinfra: API key cannot access billing data")
		}
		return err
	}
	var usage struct {
		Months []struct {
			Period    string   `json:"period"`
			TotalCost *float64 `json:"total_cost"` // cents
		} `json:"months"`
	}
	if err := c.GetJSON(ctx, base+"usage?from=current", nil, &usage); err != nil {
		return err
	}
	if checklist.Recent == nil || checklist.StripeBalance == nil || usage.Months == nil {
		return fmt.Errorf("deepinfra: invalid billing data")
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	recent := max(0, *checklist.Recent)
	// Checklist amounts are USD; positive balance = owed, negative = prepaid credit.
	balance := *checklist.StripeBalance + recent
	label := "Available credit"
	if checklist.Suspended {
		label += " — account suspended"
		if checklist.SuspendReason != "" {
			label += ": " + checklist.SuspendReason
		}
	}
	if balance > 0 {
		r.AddLimit(core.Limit{Window: "owed", Label: "Amount owed", Used: core.F64(balance), Unit: "usd"})
	}
	r.Balance("credits", label, max(0, -balance), "usd")
	if checklist.Limit != nil && *checklist.Limit > 0 {
		r.Window("billing_cycle", "Billing-cycle spending limit", recent, *checklist.Limit, "usd", nil)
	}
	monthCost := recent
	if n := len(usage.Months); n > 0 && usage.Months[n-1].TotalCost != nil {
		monthCost = max(0, *usage.Months[n-1].TotalCost/100)
	}
	// Month-to-date spend, booked at the first hour of the month (period-to-date total).
	r.Event("", apikit.MonthStart(r.Now()), core.Tokens{}, 0, monthCost, core.SourceBillingAPI)
	return nil
}
