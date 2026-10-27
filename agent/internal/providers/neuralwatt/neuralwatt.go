// Package neuralwatt ports CodexBar's Neuralwatt plugin: GET {base}/v1/quota
// (kWh subscription, prepaid credit balance, key allowance, month usage).
package neuralwatt

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.neuralwatt.com"

// Provider is the registered Neuralwatt provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "neuralwatt", Name: "Neuralwatt", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"NEURALWATT_API_KEY"}, DefaultOn: true,
		Description: "Neuralwatt kWh subscription, credit balance and monthly usage",
		Docs:        "Neuralwatt API key (`tally keys set neuralwatt` or NEURALWATT_API_KEY); NEURALWATT_API_URL overrides host",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type period struct {
	CostUSD  *gatewaykit.Num `json:"cost_usd"`
	Requests *gatewaykit.Num `json:"requests"`
	Tokens   *gatewaykit.Num `json:"tokens"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "neuralwatt")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase, "NEURALWATT_API_URL")
	if err != nil {
		return err
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	c := gatewaykit.NewClient(env, "Neuralwatt", gatewaykit.Bearer(key))
	var d struct {
		Balance *struct {
			CreditsRemainingUSD *gatewaykit.Num `json:"credits_remaining_usd"`
			TotalCreditsUSD     *gatewaykit.Num `json:"total_credits_usd"`
			CreditsUsedUSD      *gatewaykit.Num `json:"credits_used_usd"`
			AccountingMethod    string          `json:"accounting_method"`
		} `json:"balance"`
		Subscription *struct {
			Plan               string          `json:"plan"`
			KWhIncluded        *gatewaykit.Num `json:"kwh_included"`
			KWhUsed            *gatewaykit.Num `json:"kwh_used"`
			KWhRemaining       *gatewaykit.Num `json:"kwh_remaining"`
			CurrentPeriodStart string          `json:"current_period_start"`
			CurrentPeriodEnd   string          `json:"current_period_end"`
		} `json:"subscription"`
		Key *struct {
			Name      string `json:"name"`
			Allowance *struct {
				LimitUSD *gatewaykit.Num `json:"limit_usd"`
				SpentUSD *gatewaykit.Num `json:"spent_usd"`
				Period   string          `json:"period"`
				Blocked  bool            `json:"blocked"`
			} `json:"allowance"`
		} `json:"key"`
		Usage *struct {
			CurrentMonth *period `json:"current_month"`
		} `json:"usage"`
	}
	if err := c.GetJSON(ctx, base+"/quota", nil, &d); err != nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return err
	}
	if d.Balance == nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("Neuralwatt: missing balance object")
	}
	plan, billing := "", core.BillingAPI
	if d.Subscription != nil && strings.TrimSpace(d.Subscription.Plan) != "" {
		plan, billing = gatewaykit.TitleCase(d.Subscription.Plan)+" plan", core.BillingSubscription
	} else if d.Balance.AccountingMethod != "" {
		plan = gatewaykit.TitleCase(d.Balance.AccountingMethod)
	}
	r.SetKeyAccount(key, plan, billing)
	b := d.Balance
	switch {
	case b.CreditsRemainingUSD != nil:
		r.Balance("credits", "Prepaid credit balance", b.CreditsRemainingUSD.F(), "usd")
	case b.TotalCreditsUSD != nil && b.CreditsUsedUSD != nil:
		r.Window("credits", "Prepaid credits used", b.CreditsUsedUSD.F(), b.TotalCreditsUSD.F(), "usd", nil)
	}
	if s := d.Subscription; s != nil {
		included := s.KWhIncluded.F()
		if included <= 0 && s.KWhUsed != nil && s.KWhRemaining != nil {
			included = s.KWhUsed.F() + s.KWhRemaining.F()
		}
		used := s.KWhUsed.F()
		if s.KWhUsed == nil && s.KWhRemaining != nil {
			used = included - s.KWhRemaining.F()
		}
		if included > 0 {
			r.Window("monthly", "Included energy", used, included, "kwh", gatewaykit.ParseTimePtr(s.CurrentPeriodEnd))
		}
	}
	if d.Key != nil && d.Key.Allowance != nil {
		a := d.Key.Allowance
		label := "Key " + gatewaykit.FirstNonEmpty(a.Period, "allowance")
		if a.Blocked {
			r.Percent("key_allowance", label, 100, nil)
		} else if a.LimitUSD.F() > 0 {
			r.Window("key_allowance", label, a.SpentUSD.F(), a.LimitUSD.F(), "usd", nil)
		}
	}
	if d.Usage != nil && d.Usage.CurrentMonth != nil {
		m := d.Usage.CurrentMonth
		r.Event("", gatewaykit.MonthStart(r.Now()), core.Tokens{Input: m.Tokens.I()}, int(m.Requests.I()), m.CostUSD.F(), core.SourceBillingAPI)
	}
	return nil
}
