// Package zenmux ports CodexBar's ZenMux plugin: Management API
// /api/v1/management/subscription/detail (+ optional payg/balance).
package zenmux

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://zenmux.ai"

// Provider is the registered ZenMux provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "zenmux", Name: "ZenMux", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"ZENMUX_MANAGEMENT_API_KEY"}, DefaultOn: true,
		Description: "ZenMux subscription 5-hour / 7-day flow quotas and PAYG balance",
		Docs:        "ZenMux Management API key, not an inference key (`tally keys set zenmux` or ZENMUX_MANAGEMENT_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type quota struct {
	UsagePercentage *gatewaykit.Num `json:"usage_percentage"`
	MaxFlows        *gatewaykit.Num `json:"max_flows"`
	UsedFlows       *gatewaykit.Num `json:"used_flows"`
	ResetsAt        string          `json:"resets_at"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "zenmux")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	base += "/api/v1/management/"
	c := gatewaykit.NewClient(env, "ZenMux", gatewaykit.Bearer(key))
	var env1 struct {
		Success bool `json:"success"`
		Data    *struct {
			Plan *struct {
				Tier      string `json:"tier"`
				ExpiresAt string `json:"expires_at"`
			} `json:"plan"`
			AccountStatus string `json:"account_status"`
			Quota5Hour    *quota `json:"quota_5_hour"`
			Quota7Day     *quota `json:"quota_7_day"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, base+"subscription/detail", nil, &env1); err != nil {
		r.SetKeyAccount(key, "", core.BillingSubscription)
		return err
	}
	d := env1.Data
	if !env1.Success || d == nil || d.Plan == nil {
		r.SetKeyAccount(key, "", core.BillingSubscription)
		return fmt.Errorf("ZenMux: invalid Management API response")
	}
	plan := ""
	if t := strings.TrimSpace(d.Plan.Tier); t != "" {
		plan = gatewaykit.TitleCase(t) + " plan"
	}
	if st := strings.TrimSpace(d.AccountStatus); st != "" && !strings.EqualFold(st, "healthy") {
		plan = strings.TrimPrefix(plan+" · "+gatewaykit.TitleCase(st), " · ")
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)
	add := func(window, label string, q *quota) {
		if q == nil || q.UsagePercentage == nil {
			return
		}
		pct := q.UsagePercentage.F() * 100
		if pct > 100 {
			pct = 100
		}
		l := core.Limit{Window: window, Label: label, UsedPercent: core.F64(pct), Unit: "requests",
			ResetsAt: gatewaykit.ParseTimePtr(q.ResetsAt)}
		if q.MaxFlows != nil {
			l.Used, l.Limit = core.F64(q.UsedFlows.F()), core.F64(q.MaxFlows.F())
		}
		r.AddLimit(l)
	}
	add("session", "5-hour flows", d.Quota5Hour)
	add("weekly", "7-day flows", d.Quota7Day)
	// PAYG balance is best effort (CodexBar: INCLUDE_PAYG toggle).
	var bal struct {
		Success bool `json:"success"`
		Data    *struct {
			Currency     string          `json:"currency"`
			TotalCredits *gatewaykit.Num `json:"total_credits"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, base+"payg/balance", nil, &bal); err == nil && bal.Success && bal.Data != nil &&
		strings.EqualFold(strings.TrimSpace(bal.Data.Currency), "usd") && bal.Data.TotalCredits != nil {
		r.Balance("credits", "PAYG balance", bal.Data.TotalCredits.F(), "usd")
	}
	return nil
}
