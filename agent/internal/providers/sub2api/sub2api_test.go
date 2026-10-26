package sub2api

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestSub2API(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/usage": gktest.JSON(`{"mode":"subscription","isValid":true,"planName":"Claude Max","balance":3.5,
			"subscription":{"daily_usage_usd":2,"weekly_usage_usd":10,"monthly_usage_usd":40,"daily_limit_usd":8,"weekly_limit_usd":40,"monthly_limit_usd":null},
			"rate_limits":[{"window":"5h","limit":5,"used":1,"remaining":4,"reset_at":"2026-10-26T18:00:00Z"}],
			"usage":{"today":{"requests":7,"total_tokens":7000,"actual_cost":2},"total":{"requests":100,"total_tokens":1,"actual_cost":50}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("s2a-key-1234", map[string]string{"base_url": srv.URL}))
	if q := srv.Find("/v1/usage").URL.Query(); q.Get("days") != "30" {
		t.Fatal("query")
	}
	a := res.Accounts[0]
	if a.PlanName != "Claude Max" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account %+v", a)
	}
	if gktest.Ptr(gktest.Limit(t, res, "daily").UsedPercent) != 25 || gktest.Ptr(gktest.Limit(t, res, "weekly").UsedPercent) != 25 {
		t.Fatal("windows")
	}
	if gktest.Ptr(gktest.Limit(t, res, "rate_5h").UsedPercent) != 20 || gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 3.5 {
		t.Fatal("rate/balance")
	}
	ev := res.Events[0]
	if ev.Requests != 7 || ev.CostUSD != 2 || ev.Time.Hour() != 0 || ev.Time.Day() != 26 {
		t.Fatalf("event %+v", ev)
	}
}
