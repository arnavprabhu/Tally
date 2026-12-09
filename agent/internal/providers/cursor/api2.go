package cursor

import (
	"context"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

// A Cursor API key (`tally keys set cursor`, or a T3 Code Grok Build instance) is
// exchanged for an access token that cursor.com's dashboard rejects as a session
// cookie. It is used the way cursor-agent and T3 Code use it instead: as a bearer
// token for the Connect-JSON DashboardService on api2.cursor.sh, which serves the
// current-period plan usage and the same usage events as the dashboard.

// apiKeySession exchanges a Cursor API key for an api2 session.
func apiKeySession(ctx context.Context, env *core.Env, key, source string) (session, error) {
	tok, err := exchangeAPIKey(ctx, env, key)
	if err != nil {
		return session{}, err
	}
	s := session{bearer: tok, source: source}
	if claims, err := idekit.JWTClaims(tok); err == nil {
		s.subject, s.email = idekit.Str(claims["sub"]), idekit.Str(claims["email"])
	}
	return s, nil
}

func rpcRequest(tok, method string, body any) idekit.Request {
	if body == nil {
		body = map[string]any{}
	}
	return idekit.Request{
		Method: "POST",
		URL:    apiBase + "/aiserver.v1.DashboardService/" + method,
		Header: map[string]string{
			"Authorization":            "Bearer " + tok,
			"Connect-Protocol-Version": "1",
			"X-Cursor-Client-Type":     "cli",
		},
		Body: body,
	}
}

func rpc(ctx context.Context, env *core.Env, tok, method string, out any) error {
	return idekit.JSON(ctx, env, rpcRequest(tok, method, nil), out)
}

// periodUsage mirrors DashboardService/GetCurrentPeriodUsage.
type periodUsage struct {
	BillingCycleStart string `json:"billingCycleStart"`
	BillingCycleEnd   string `json:"billingCycleEnd"`
	PlanUsage         *struct {
		AutoPercentUsed  *float64 `json:"autoPercentUsed"`
		APIPercentUsed   *float64 `json:"apiPercentUsed"`
		TotalPercentUsed *float64 `json:"totalPercentUsed"`
	} `json:"planUsage"`
	SpendLimitUsage *struct {
		LimitType string `json:"limitType"`
	} `json:"spendLimitUsage"`
}

// summary maps the period usage onto the cursor.com usage summary, so the limits
// come out the same: the included-usage % (and its auto / API split) and the reset.
func (p periodUsage) summary() UsageSummary {
	s := UsageSummary{BillingCycleStart: p.BillingCycleStart, BillingCycleEnd: p.BillingCycleEnd}
	if p.SpendLimitUsage != nil {
		s.LimitType = p.SpendLimitUsage.LimitType
	}
	if pu := p.PlanUsage; pu != nil {
		s.IndividualUsage = &individualUsage{Plan: &planUsage{
			AutoPercentUsed: pu.AutoPercentUsed, APIPercentUsed: pu.APIPercentUsed, TotalPercentUsed: pu.TotalPercentUsed,
		}}
	}
	return s
}
