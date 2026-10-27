// Package flora ports CodexBar's FLORA plugin:
// GET app.flora.ai/api/v1/workspaces/{ws}/usage (balance + month-to-date spend).
package flora

import (
	"context"
	"fmt"
	"regexp"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://app.flora.ai"

var wsRe = regexp.MustCompile(`^ws_[A-Za-z0-9]+$`)

// Provider is the registered FLORA provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "flora", Name: "FLORA", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"FLORA_API_KEY"}, DefaultOn: true,
		Description: "FLORA workspace balance and month-to-date spend",
		Docs:        "FLORA API key with billing permission (`tally keys set flora` or FLORA_API_KEY) + workspace ID ws_… (options.workspace_id or FLORA_WORKSPACE_ID)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "flora")
	if err != nil {
		return err
	}
	ws := gatewaykit.Setting(env, "workspace_id", "FLORA_WORKSPACE_ID")
	if !wsRe.MatchString(ws) {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("flora: set the workspace ID ws_… (options.workspace_id or FLORA_WORKSPACE_ID)")
	}
	r.SetAccount("flora:"+ws, "Workspace "+ws, "", core.BillingAPI)
	now := r.Now()
	start := gatewaykit.MonthStart(now)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/api/v1/workspaces/%s/usage?start_date=%s&end_date=%s", base, ws,
		start.Format("2006-01-02"), now.Format("2006-01-02"))
	c := gatewaykit.NewClient(env, "FLORA", gatewaykit.Bearer(key))
	var d struct {
		AvailableCost *gatewaykit.Num `json:"available_cost"`
		Currency      string          `json:"currency"`
		BalanceScope  string          `json:"balance_scope"`
		MemberLimit   *struct {
			LimitCost *gatewaykit.Num `json:"limit_cost"`
			Period    string          `json:"period"`
		} `json:"member_limit"`
		Spend *struct {
			Status         string          `json:"status"`
			TotalCost      *gatewaykit.Num `json:"total_cost"`
			ClassifiedRuns *gatewaykit.Num `json:"classified_runs"`
		} `json:"spend"`
	}
	if err := c.GetJSON(ctx, u, nil, &d); err != nil {
		return err
	}
	if d.AvailableCost == nil {
		return fmt.Errorf("FLORA: unrecognized workspace usage response")
	}
	unit := "usd"
	if d.Currency != "" && d.Currency != "USD" {
		unit = d.Currency
	}
	label := "Available balance"
	if d.BalanceScope == "caller" {
		label = "Your allowance remaining"
	}
	r.Balance("credits", label, d.AvailableCost.F(), unit)
	if d.Spend != nil && d.Spend.Status == "available" && d.Spend.TotalCost != nil {
		cost := d.Spend.TotalCost.F()
		if unit != "usd" {
			cost = 0 // only USD is booked as spend
		}
		r.Event("", start, core.Tokens{}, int(d.Spend.ClassifiedRuns.I()), cost, core.SourceBillingAPI)
	}
	return nil
}
