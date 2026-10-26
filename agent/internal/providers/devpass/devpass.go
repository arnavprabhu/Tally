// Package devpass reports DevPass (LLM Gateway) billing-cycle plan credits and
// premium weekly usage via GET https://api.llmgateway.io/v1/key with a regular
// gateway API key (`tally keys set devpass` or DEVPASS_API_KEY).
// Port of CodexBar Resources/Plugins/devpass.js.
package devpass

import (
	"context"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "devpass"

var apiURL = "https://api.llmgateway.io/v1/key"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "DevPass",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"DEVPASS_API_KEY"},
			Description: "DevPass plan credits, premium weekly usage and key spend",
			Docs:        "Regular LLM Gateway API key: `tally keys set devpass` or DEVPASS_API_KEY",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := idekit.Key(env)
	if key == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiURL, Header: map[string]string{"Authorization": idekit.Bearer(key)}}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

var planPrices = map[string]float64{} // allowances come from the API; prices unknown

func parse(root map[string]any) (*core.Result, error) {
	data := idekit.Obj(root["data"])
	plan := idekit.Str(data["devPlan"])
	switch plan {
	case "none", "lite", "pro", "max":
	default:
		return nil, idekit.Errf(id, "unrecognized usage response")
	}
	b := idekit.NewBuilder(id)
	if plan == "none" {
		b.Account("", "", "Pay as you go", core.BillingAPI, nil)
	} else {
		b.Account("", "", "DevPass "+idekit.TitleCase(plan), core.BillingSubscription, idekit.Price(planPrices[plan]))
		used := idekit.NumOr(data["devPlanCreditsUsed"], 0)
		limit := idekit.NumOr(data["devPlanCreditsLimit"], 0)
		if limit > 0 {
			b.Amount("monthly", "Plan credits (cycle)", "usd", used, limit, nil)
		}
		wUsed := idekit.NumOr(data["devPlanPremiumCreditsUsed"], 0)
		wLimit := idekit.NumOr(data["devPlanPremiumWeeklyLimit"], 0)
		if wLimit > 0 {
			b.Amount("weekly", "Premium weekly", "usd", wUsed, wLimit, idekit.TimeP(data["devPlanPremiumWeekResetsAt"]))
		}
	}
	if u, ok := idekit.Num(data["usage"]); ok {
		if l, ok := idekit.Num(data["limit"]); ok && l > 0 {
			b.Amount("key_spend", "API key spend (all time)", "usd", u, l, nil)
		} else {
			b.Counter("key_spend", "API key spend (all time)", "usd", u, nil)
		}
	}
	return b.Result(), nil
}
