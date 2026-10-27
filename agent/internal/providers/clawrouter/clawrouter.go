// Package clawrouter ports CodexBar's ClawRouter plugin: GET {base}/v1/usage
// (monthly budget ledger + usage summary, micro-dollar amounts).
package clawrouter

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://clawrouter.openclaw.ai"

// Provider is the registered ClawRouter provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "clawrouter", Name: "ClawRouter", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"CLAWROUTER_API_KEY"}, DefaultOn: true,
		Description: "ClawRouter monthly budget, spend, requests and tokens",
		Docs:        "ClawRouter policy key (`tally keys set clawrouter` or CLAWROUTER_API_KEY); optional CLAWROUTER_BASE_URL / options.base_url",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var monthRe = regexp.MustCompile(`(\d{4})-(\d{2})$`)

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "clawrouter")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase, "CLAWROUTER_BASE_URL")
	if err != nil {
		return err
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	c := gatewaykit.NewClient(env, "ClawRouter", gatewaykit.Bearer(key))
	var d struct {
		Budget *struct {
			Configured  bool            `json:"configured"`
			Ledger      string          `json:"ledger"`
			LimitMicros *gatewaykit.Num `json:"limitMicros"`
			SpentMicros *gatewaykit.Num `json:"spentMicros"`
			WindowKey   string          `json:"windowKey"`
		} `json:"budget"`
		Usage *struct {
			Summary *struct {
				RequestCount     *gatewaykit.Num `json:"requestCount"`
				InputTokens      *gatewaykit.Num `json:"inputTokens"`
				OutputTokens     *gatewaykit.Num `json:"outputTokens"`
				TotalTokens      *gatewaykit.Num `json:"totalTokens"`
				ActualCostMicros *gatewaykit.Num `json:"actualCostMicros"`
			} `json:"summary"`
			Providers []struct {
				Provider string `json:"provider"`
			} `json:"providers"`
		} `json:"usage"`
	}
	if err := c.GetJSON(ctx, base+"/usage", nil, &d); err != nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return err
	}
	if d.Budget == nil || d.Usage == nil || d.Usage.Summary == nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("ClawRouter: response shape is invalid")
	}
	plan := "Unmetered"
	if d.Budget.Configured {
		plan = "Managed monthly budget"
	}
	r.SetKeyAccount(key, plan, core.BillingAPI)
	var monthStart time.Time
	if m := monthRe.FindStringSubmatch(d.Budget.WindowKey); m != nil {
		monthStart, _ = time.Parse("2006-01", m[1]+"-"+m[2])
	}
	var resets *time.Time
	if !monthStart.IsZero() {
		resets = gatewaykit.TimePtr(monthStart.AddDate(0, 1, 0))
	}
	if d.Budget.LimitMicros != nil && d.Budget.SpentMicros != nil && d.Budget.LimitMicros.F() > 0 {
		r.Window("monthly", "Monthly budget", d.Budget.SpentMicros.F()/1e6, d.Budget.LimitMicros.F()/1e6, "usd", resets)
	}
	s := d.Usage.Summary
	if monthStart.IsZero() {
		monthStart = gatewaykit.MonthStart(r.Now())
	}
	tok := core.Tokens{Input: s.InputTokens.I(), Output: s.OutputTokens.I()}
	if tok.Total() == 0 {
		tok.Input = s.TotalTokens.I()
	}
	r.Event("", monthStart, tok, int(s.RequestCount.I()), s.ActualCostMicros.F()/1e6, core.SourceBillingAPI)
	return nil
}
