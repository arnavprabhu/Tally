// Package soniox ports CodexBar's Soniox plugin: organization API
// /v1/organization/balance + /v1/organization/usage/monthly.
package soniox

import (
	"context"
	"fmt"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.soniox.com"

// Provider is the registered Soniox provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "soniox", Name: "Soniox", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"SONIOX_ORG_API_KEY"}, DefaultOn: true,
		Description: "Soniox monthly spend, budget and prepaid balance",
		Docs:        "Soniox organization API key with billing access (`tally keys set soniox` or SONIOX_ORG_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "soniox")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Soniox", gatewaykit.Bearer(key))
	var bal struct {
		Available      *gatewaykit.Num `json:"available_balance_usd"`
		InvoiceBilling *bool           `json:"invoice_billing_enabled"`
	}
	if err := c.GetJSON(ctx, base+"/v1/organization/balance", nil, &bal); err != nil {
		return err
	}
	var mon struct {
		UsageUSD  *gatewaykit.Num `json:"usage_usd"`
		BudgetUSD *gatewaykit.Num `json:"monthly_budget_usd"`
		Month     string          `json:"month"`
	}
	if err := c.GetJSON(ctx, base+"/v1/organization/usage/monthly", nil, &mon); err != nil {
		return err
	}
	if bal.Available == nil || bal.InvoiceBilling == nil || mon.UsageUSD == nil {
		return fmt.Errorf("Soniox: invalid billing data")
	}
	start, err := time.Parse("2006-01", mon.Month)
	if err != nil {
		return fmt.Errorf("Soniox: invalid billing month")
	}
	resets := start.AddDate(0, 1, 0)
	if b := mon.BudgetUSD.F(); b > 0 {
		r.Window("monthly", "Monthly budget", mon.UsageUSD.F(), b, "usd", &resets)
	}
	if !*bal.InvoiceBilling {
		r.Balance("credits", "Prepaid balance", bal.Available.F(), "usd")
	}
	r.Event("", start, core.Tokens{}, 0, mon.UsageUSD.F(), core.SourceBillingAPI)
	return nil
}
