// Package v0 reports v0 Platform API billing balance and rate-limit usage with a v0
// API key (`tally keys set v0` or V0_API_KEY; optional option scope / V0_SCOPE).
// Port of CodexBar Resources/Plugins/v0.js.
package v0

import (
	"context"
	"math"
	"net/url"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "v0"

var apiBase = "https://api.v0.dev/v1"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "v0",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"V0_API_KEY"},
			Description: "v0 billing balance and API rate limit",
			Docs:        "v0.app/settings/keys → `tally keys set v0` or V0_API_KEY; optional option scope",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := idekit.Key(env)
	if key == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	q := ""
	if s := idekit.Opt(env, "scope", "V0_SCOPE"); s != "" {
		q = "?scope=" + url.QueryEscape(s)
	}
	h := map[string]string{"Authorization": idekit.Bearer(key)}
	var billing, rate map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiBase + "/user/billing" + q, Header: h}, &billing); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiBase + "/rate-limits" + q, Header: h}, &rate); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(billing, rate)
}

func reset(v any) any {
	if n, ok := idekit.Num(v); ok && n > 0 {
		return n
	}
	return nil
}

func parse(billing, rate map[string]any) (*core.Result, error) {
	b := idekit.NewBuilder(id).Account("", "", "", core.BillingUnknown, nil)
	data := idekit.Obj(billing["data"])
	switch idekit.Str(billing["billingType"]) {
	case "token":
		bal := idekit.Obj(data["balance"])
		total, ok1 := idekit.Num(bal["total"])
		rem, ok2 := idekit.Num(bal["remaining"])
		if !ok1 || !ok2 {
			return nil, idekit.Errf(id, "billing.data.balance missing")
		}
		b.Amount("billing", "Billing balance", "credits", math.Max(0, total-rem), total,
			idekit.TimeP(reset(idekit.Get(data, "billingCycle", "end"))))
		if od, ok := idekit.Num(idekit.Get(data, "onDemand", "balance")); ok {
			b.Balance("on_demand", "On-demand balance", "credits", od, nil)
		}
	case "legacy":
		limit, ok := idekit.Num(data["limit"])
		if !ok {
			return nil, idekit.Errf(id, "billing.data.limit missing")
		}
		if rem, ok := idekit.Num(data["remaining"]); ok {
			b.Amount("billing", "Billing allowance", "credits", math.Max(0, limit-rem), limit, idekit.TimeP(reset(data["reset"])))
		}
	default:
		return nil, idekit.Errf(id, "unknown billingType")
	}
	if limit, ok := idekit.Num(rate["limit"]); ok {
		if rem, ok := idekit.Num(rate["remaining"]); ok {
			b.Amount("rate_limit", "API rate limit", "requests", math.Max(0, limit-rem), limit, idekit.TimeP(reset(rate["reset"])))
		}
	}
	return b.Result(), nil
}
