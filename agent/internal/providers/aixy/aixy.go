// Package aixy ports CodexBar's Aixy plugin: GET {base}/v1/usage (key.usage
// object: applicable budgets + last-7-day usage).
package aixy

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.aixy-gateway.com"

// Provider is the registered Aixy provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "aixy", Name: "Aixy", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"AIXY_API_KEY"}, DefaultOn: true,
		Description: "Aixy gateway key budgets and 7-day usage",
		Docs:        "Aixy key (`tally keys set aixy` or AIXY_API_KEY); self-hosted: options.base_url or AIXY_BASE_URL",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "aixy")
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(gatewaykit.SelfHostedURL(env, defaultBase, "AIXY_BASE_URL"), "/v1")
	c := gatewaykit.NewClient(env, "Aixy", gatewaykit.Bearer(key))
	var d struct {
		Object   string `json:"object"`
		Currency string `json:"currency"`
		Key      struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			ProjectID   string `json:"project_id"`
			ProjectName string `json:"project_name"`
		} `json:"key"`
		Budgets []struct {
			ID           string          `json:"id"`
			Scope        string          `json:"scope"`
			Interval     string          `json:"interval"`
			Enforcement  string          `json:"enforcement"`
			Shared       bool            `json:"shared"`
			LimitUSD     *gatewaykit.Num `json:"limit_usd"`
			SpendStatus  string          `json:"spend_status"`
			SpendUSD     *gatewaykit.Num `json:"spend_usd"`
			ResetsAt     string          `json:"resets_at"`
			Availability struct {
				Status      string          `json:"status"`
				SpentUSD    *gatewaykit.Num `json:"spent_usd"`
				ReservedUSD *gatewaykit.Num `json:"reserved_usd"`
			} `json:"availability"`
		} `json:"budgets"`
		Usage *struct {
			Window      string          `json:"window"`
			Requests    *gatewaykit.Num `json:"requests"`
			TotalTokens *gatewaykit.Num `json:"total_tokens"`
			SpendUSD    *gatewaykit.Num `json:"spend_usd"`
		} `json:"usage"`
	}
	if err := c.GetJSON(ctx, base+"/v1/usage", nil, &d); err != nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return err
	}
	if d.Object != "key.usage" || d.Currency != "USD" || d.Key.ID == "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("Aixy: unsupported usage contract")
	}
	label := gatewaykit.FirstNonEmpty(d.Key.Name, d.Key.ID)
	if p := gatewaykit.FirstNonEmpty(d.Key.ProjectName, d.Key.ProjectID); p != "" {
		label += " · " + p
	}
	r.SetAccount("aixy:"+base+":key:"+d.Key.ID, label, "", core.BillingAPI)
	for _, b := range d.Budgets {
		if b.ID == "" || b.LimitUSD.F() <= 0 {
			continue
		}
		hard := b.Enforcement == "hard"
		var used float64
		known := false
		if hard && b.Availability.Status == "available" {
			used, known = b.Availability.SpentUSD.F()+b.Availability.ReservedUSD.F(), true
		} else if !hard && b.SpendStatus == "available" {
			used, known = b.SpendUSD.F(), true
		}
		if !known {
			continue
		}
		window := b.Interval
		if window == "lifetime" || window == "" {
			window = "budget"
		}
		window = window + "_" + b.Scope + "_" + b.ID
		lbl := fmt.Sprintf("%s %s budget (%s)", gatewaykit.TitleCase(b.Scope), b.Interval, map[bool]string{true: "hard", false: "monitor"}[hard])
		r.Window(window, lbl, used, b.LimitUSD.F(), "usd", gatewaykit.ParseTimePtr(b.ResetsAt))
	}
	if u := d.Usage; u != nil && u.Window == "7d" && u.SpendUSD != nil {
		// Rolling 7-day attributed spend: reported as a window, not hour buckets.
		r.AddLimit(core.Limit{Window: "spend_7d", Label: "Last 7 days attributed spend", Used: core.F64(u.SpendUSD.F()), Unit: "usd"})
	}
	return nil
}
