// Package sub2api ports CodexBar's sub2api plugin: GET {base}/v1/usage?days=30
// (subscription daily/weekly/monthly USD limits, quota, rate limits, today's usage).
package sub2api

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

// Provider is the registered sub2api provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "sub2api", Name: "sub2api", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"SUB2API_API_KEY"}, DefaultOn: true,
		Description: "sub2api subscription limits, balance and today's usage",
		Docs:        "Self-hosted sub2api: key (`tally keys set sub2api` or SUB2API_API_KEY) + base URL (options.base_url or SUB2API_BASE_URL)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var v1Re = regexp.MustCompile(`/v1(?:/usage)?$`)

type totals struct {
	Requests    *gatewaykit.Num `json:"requests"`
	TotalTokens *gatewaykit.Num `json:"total_tokens"`
	ActualCost  *gatewaykit.Num `json:"actual_cost"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "sub2api")
	if err != nil {
		return err
	}
	base := gatewaykit.SelfHostedURL(env, "", "SUB2API_BASE_URL")
	if base == "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("sub2api: set the base URL (options.base_url or SUB2API_BASE_URL)")
	}
	if !v1Re.MatchString(base) {
		base += "/v1"
	}
	if !strings.HasSuffix(base, "/usage") {
		base += "/usage"
	}
	c := gatewaykit.NewClient(env, "sub2api", gatewaykit.Bearer(key))
	var d struct {
		IsValid   *bool           `json:"isValid"`
		PlanName  string          `json:"planName"`
		Balance   *gatewaykit.Num `json:"balance"`
		Unit      string          `json:"unit"`
		ExpiresAt string          `json:"expires_at"`
		Quota     *struct {
			Limit *gatewaykit.Num `json:"limit"`
			Used  *gatewaykit.Num `json:"used"`
			Unit  string          `json:"unit"`
		} `json:"quota"`
		Subscription *struct {
			DailyUsage   *gatewaykit.Num `json:"daily_usage_usd"`
			WeeklyUsage  *gatewaykit.Num `json:"weekly_usage_usd"`
			MonthlyUsage *gatewaykit.Num `json:"monthly_usage_usd"`
			DailyLimit   *gatewaykit.Num `json:"daily_limit_usd"`
			WeeklyLimit  *gatewaykit.Num `json:"weekly_limit_usd"`
			MonthlyLimit *gatewaykit.Num `json:"monthly_limit_usd"`
		} `json:"subscription"`
		RateLimits []struct {
			Window  string          `json:"window"`
			Limit   *gatewaykit.Num `json:"limit"`
			Used    *gatewaykit.Num `json:"used"`
			ResetAt string          `json:"reset_at"`
		} `json:"rate_limits"`
		Usage *struct {
			Today *totals `json:"today"`
		} `json:"usage"`
	}
	if err := c.GetJSON(ctx, base+"?days=30&timezone=UTC", nil, &d); err != nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return err
	}
	billing := core.BillingAPI
	if d.Subscription != nil {
		billing = core.BillingSubscription
	}
	r.SetKeyAccount(key, d.PlanName, billing)
	if d.IsValid != nil && !*d.IsValid {
		return fmt.Errorf("sub2api: key rejected (inactive or not assigned to a group)")
	}
	unit := strings.ToLower(gatewaykit.FirstNonEmpty(d.Unit, "usd"))
	if s := d.Subscription; s != nil {
		for _, w := range []struct {
			window, label string
			used, limit   *gatewaykit.Num
		}{{"daily", "Daily limit", s.DailyUsage, s.DailyLimit}, {"weekly", "Weekly limit", s.WeeklyUsage, s.WeeklyLimit},
			{"monthly", "Monthly limit", s.MonthlyUsage, s.MonthlyLimit}} {
			if w.limit.F() > 0 {
				r.Window(w.window, w.label, w.used.F(), w.limit.F(), "usd", nil)
			}
		}
	} else if q := d.Quota; q != nil && q.Limit.F() > 0 {
		r.Window("quota", "Quota", q.Used.F(), q.Limit.F(), strings.ToLower(gatewaykit.FirstNonEmpty(q.Unit, unit)), nil)
	}
	for _, rl := range d.RateLimits {
		if rl.Window == "" || rl.Limit.F() <= 0 {
			continue
		}
		r.Window("rate_"+strings.ToLower(rl.Window), rl.Window+" limit", rl.Used.F(), rl.Limit.F(), "usd", gatewaykit.ParseTimePtr(rl.ResetAt))
	}
	if d.Balance != nil {
		r.Balance("credits", "Balance", d.Balance.F(), unit)
	}
	if d.Usage != nil && d.Usage.Today != nil {
		t := d.Usage.Today
		r.Event("", gatewaykit.DayStart(r.Now()), core.Tokens{Input: t.TotalTokens.I()}, int(t.Requests.I()), t.ActualCost.F(), core.SourceBillingAPI)
	}
	return nil
}
