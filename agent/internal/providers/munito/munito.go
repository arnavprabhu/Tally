// Package munito ports CodexBar's Munito plugin: Admin API
// /admin/v1/limits (day/month spend vs limits) + /admin/v1/organization.
package munito

import (
	"context"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.munito.ai"

// Provider is the registered Munito provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "munito", Name: "Munito", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"MUNITO_API_KEY", "MUNITO_ADMIN_KEY"}, DefaultOn: true,
		Description: "Munito daily / monthly spend vs limits",
		Docs:        "Munito admin key with Read account data (`tally keys set munito` or MUNITO_API_KEY / MUNITO_ADMIN_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "munito")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	base += "/admin/v1"
	c := gatewaykit.NewClient(env, "Munito", gatewaykit.Bearer(key))
	var org struct {
		ID        gatewaykit.Str `json:"id"`
		Name      string         `json:"name"`
		UsageTier string         `json:"usage_tier"`
	}
	_ = c.GetJSON(ctx, base+"/organization", nil, &org) // best effort
	var d struct {
		UsageTier string `json:"usage_tier"`
		Periods   []struct {
			Period   string          `json:"period"`
			SpentUSD *gatewaykit.Num `json:"spent_usd"`
			LimitUSD *gatewaykit.Num `json:"limit_usd"`
		} `json:"periods"`
	}
	err = c.GetJSON(ctx, base+"/limits", nil, &d)
	tier := gatewaykit.FirstNonEmpty(d.UsageTier, org.UsageTier)
	if org.ID != "" {
		r.SetAccount("munito:org:"+org.ID.String(), gatewaykit.FirstNonEmpty(org.Name, org.ID.String()), tier, core.BillingAPI)
	} else {
		r.SetKeyAccount(key, tier, core.BillingAPI)
	}
	if err != nil {
		return err
	}
	now := r.Now()
	for _, p := range d.Periods {
		var window, label string
		var reset time.Time
		switch p.Period {
		case "day":
			window, label = "daily", "Today's spend"
			reset = gatewaykit.DayStart(now).AddDate(0, 0, 1)
		case "month":
			window, label = "monthly", "This month's spend"
			reset = gatewaykit.NextMonth(now)
			r.Event("", gatewaykit.MonthStart(now), core.Tokens{}, 0, p.SpentUSD.F(), core.SourceBillingAPI)
		default:
			continue
		}
		if p.LimitUSD.F() > 0 {
			r.Window(window, label, p.SpentUSD.F(), p.LimitUSD.F(), "usd", gatewaykit.TimePtr(reset))
		} else {
			r.AddLimit(core.Limit{Window: window, Label: label, Used: core.F64(p.SpentUSD.F()), Unit: "usd", ResetsAt: gatewaykit.TimePtr(reset)})
		}
	}
	return nil
}
