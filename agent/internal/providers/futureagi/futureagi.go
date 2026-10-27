// Package futureagi ports CodexBar's Future AGI plugin:
// GET api.futureagi.com/usage/v2/usage-overview/ (meters vs free allowance).
package futureagi

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.futureagi.com"

// Provider is the registered Future AGI provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "futureagi", Name: "Future AGI", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"FI_API_KEY"}, DefaultOn: true,
		Description: "Future AGI billing-period meters and estimated cost",
		Docs:        "Future AGI API key (`tally keys set futureagi` or FI_API_KEY) + secret key (options.secret_key or FI_SECRET_KEY, or store the key as \"<api_key>:<secret_key>\")",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "futureagi")
	if err != nil {
		return err
	}
	secret := gatewaykit.Setting(env, "secret_key", "FI_SECRET_KEY")
	if secret == "" {
		if a, b, ok := strings.Cut(key, ":"); ok {
			key, secret = a, b
		}
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	if secret == "" {
		return fmt.Errorf("futureagi: requires both an API key and a secret key (options.secret_key or FI_SECRET_KEY)")
	}
	c := gatewaykit.NewClient(env, "Future AGI", map[string]string{"x-api-key": key, "X-Secret-Key": secret})
	var body struct {
		Status bool `json:"status"`
		Result *struct {
			BillingPeriodStart string          `json:"billing_period_start"`
			BillingPeriodEnd   string          `json:"billing_period_end"`
			PlanDisplayName    string          `json:"plan_display_name"`
			TotalEstimatedCost *gatewaykit.Num `json:"total_estimated_cost"`
			Dimensions         []struct {
				Key           string          `json:"key"`
				DisplayName   string          `json:"display_name"`
				DisplayUnit   string          `json:"display_unit"`
				CurrentUsage  *gatewaykit.Num `json:"current_usage"`
				FreeAllowance *gatewaykit.Num `json:"free_allowance"`
			} `json:"dimensions"`
		} `json:"result"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/usage/v2/usage-overview/", nil, &body); err != nil {
		return err
	}
	d := body.Result
	if !body.Status || d == nil {
		return fmt.Errorf("Future AGI: unrecognized usage overview")
	}
	start, ok1 := gatewaykit.ParseTime(d.BillingPeriodStart)
	end, ok2 := gatewaykit.ParseTime(d.BillingPeriodEnd)
	if !ok1 || !ok2 || !end.After(start) {
		return fmt.Errorf("Future AGI: invalid billing period")
	}
	r.Account.PlanName = d.PlanDisplayName
	for _, m := range d.Dimensions {
		if m.Key == "" || m.FreeAllowance.F() <= 0 {
			continue
		}
		unit := strings.ToLower(strings.TrimSpace(m.DisplayUnit))
		if unit == "" {
			unit = "units"
		}
		r.Window(m.Key, gatewaykit.FirstNonEmpty(m.DisplayName, m.Key)+" (free allowance)", m.CurrentUsage.F(), m.FreeAllowance.F(), unit, gatewaykit.TimePtr(end))
	}
	if d.TotalEstimatedCost != nil {
		// Billing-period-to-date estimate, booked at the period's first hour.
		r.Event("", start, core.Tokens{}, 0, d.TotalEstimatedCost.F(), core.SourceBillingAPI)
	}
	return nil
}
