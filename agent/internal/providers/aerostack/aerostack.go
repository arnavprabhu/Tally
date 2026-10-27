// Package aerostack ports CodexBar's Aerostack plugin: GET /api/billing/usage.
package aerostack

import (
	"context"
	"fmt"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.aerostack.dev"

// Provider is the registered Aerostack provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "aerostack", Name: "Aerostack", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"AEROSTACK_TOKEN"}, DefaultOn: true,
		Description: "Aerostack monthly AI-token allowance",
		Docs:        "Aerostack billing API with an account JWT (`tally keys set aerostack` or AEROSTACK_TOKEN)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "aerostack")
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Aerostack", gatewaykit.Bearer(key))
	var d struct {
		Tier   string `json:"tier"`
		Period string `json:"period"`
		Usage  struct {
			AITokens *struct {
				Used  *gatewaykit.Num `json:"used"`
				Limit *gatewaykit.Num `json:"limit"`
			} `json:"ai_tokens"`
		} `json:"usage"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/api/billing/usage", nil, &d); err != nil {
		return err
	}
	r.SetKeyAccount(key, d.Tier, core.BillingSubscription)
	t := d.Usage.AITokens
	if t == nil || (t.Used == nil && t.Limit == nil) {
		return fmt.Errorf("Aerostack: unrecognized AI-token usage response")
	}
	var resets *time.Time
	if p, err := time.Parse("2006-01", d.Period); err == nil {
		resets = gatewaykit.TimePtr(p.AddDate(0, 1, 0))
	}
	if t.Limit != nil {
		r.Window("monthly", "Monthly AI tokens", t.Used.F(), t.Limit.F(), "tokens", resets)
	}
	return nil
}
