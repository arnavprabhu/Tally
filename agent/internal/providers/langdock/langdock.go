// Package langdock ports CodexBar's Langdock plugin (browser-session only):
// tRPC usageSettings.getPersonalUsage (session + weekly usage percentages).
package langdock

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://app.langdock.com"

// Provider is the registered Langdock provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "langdock", Name: "Langdock", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "Langdock personal session / weekly usage limits",
		Docs:        gatewaykit.CookieDocs("langdock", "app.langdock.com (needs auth_token)"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "langdock", "app.langdock.com")
	if err != nil {
		return err
	}
	r.SetAccount("langdock:browser-session", "Langdock (browser session)", "", core.BillingSubscription)
	input := url.QueryEscape(`{"0":{"json":null,"meta":{"values":["undefined"],"v":1}}}`)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Langdock", map[string]string{"Cookie": cookie, "Referer": defaultBase + "/settings/account/usage"})
	var raw []struct {
		Error  json.RawMessage `json:"error"`
		Result *struct {
			Data struct {
				JSON struct {
					HasIncludedUsageLimits *bool `json:"hasIncludedUsageLimits"`
					PlanUsage              *struct {
						SessionUsageLimitsEnabled bool            `json:"sessionUsageLimitsEnabled"`
						SessionUsagePercent       *gatewaykit.Num `json:"sessionUsagePercent"`
						SessionResetsAt           string          `json:"sessionResetsAt"`
						WeeklyUsagePercent        *gatewaykit.Num `json:"weeklyUsagePercent"`
						WeeklyResetsAt            string          `json:"weeklyResetsAt"`
					} `json:"planUsage"`
				} `json:"json"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := c.GetJSON(ctx, base+"/api/trpc/usageSettings.getPersonalUsage?batch=1&input="+input, nil, &raw); err != nil {
		return err
	}
	if len(raw) != 1 {
		return fmt.Errorf("Langdock: unexpected personal usage response")
	}
	if len(raw[0].Error) > 0 && string(raw[0].Error) != "null" {
		return fmt.Errorf("Langdock: request rejected (session expired? paste a fresh Cookie header)")
	}
	if raw[0].Result == nil {
		return fmt.Errorf("Langdock: unexpected personal usage response")
	}
	p := raw[0].Result.Data.JSON
	if (p.HasIncludedUsageLimits != nil && !*p.HasIncludedUsageLimits) || p.PlanUsage == nil {
		return nil // plan has no included usage limits
	}
	if p.PlanUsage.SessionUsageLimitsEnabled && p.PlanUsage.SessionUsagePercent != nil {
		r.Percent("session", "Session (5h)", p.PlanUsage.SessionUsagePercent.F(), gatewaykit.ParseTimePtr(p.PlanUsage.SessionResetsAt))
	}
	if p.PlanUsage.WeeklyUsagePercent != nil {
		r.Percent("weekly", "Weekly", p.PlanUsage.WeeklyUsagePercent.F(), gatewaykit.ParseTimePtr(p.PlanUsage.WeeklyResetsAt))
	}
	return nil
}
