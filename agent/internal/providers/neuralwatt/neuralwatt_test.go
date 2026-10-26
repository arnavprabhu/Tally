package neuralwatt

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestNeuralwatt(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/quota": gktest.JSON(`{"snapshot_at":"2026-10-26T15:00:00Z",
			"balance":{"credits_remaining_usd":12.5,"total_credits_usd":20,"credits_used_usd":7.5,"accounting_method":"energy"},
			"subscription":{"plan":"starter","status":"active","kwh_included":10,"kwh_used":2.5,"kwh_remaining":7.5,
				"current_period_start":"2026-10-01T00:00:00Z","current_period_end":"2026-11-01T00:00:00Z","auto_renew":true},
			"key":{"name":"k","allowance":{"limit_usd":10,"spent_usd":5,"period":"monthly","blocked":false}},
			"usage":{"current_month":{"cost_usd":3.2,"energy_kwh":2.5,"requests":40,"tokens":50000}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("nw-key-123456", map[string]string{"base_url": srv.URL}))
	a := res.Accounts[0]
	if a.PlanName != "Starter plan" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account %+v", a)
	}
	if gktest.Ptr(gktest.Limit(t, res, "monthly").UsedPercent) != 25 || gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 12.5 {
		t.Fatal("monthly/credits")
	}
	if gktest.Ptr(gktest.Limit(t, res, "key_allowance").UsedPercent) != 50 {
		t.Fatal("allowance")
	}
	if ev := res.Events[0]; ev.CostUSD != 3.2 || ev.Requests != 40 || ev.Tokens.Input != 50000 {
		t.Fatalf("event %+v", ev)
	}
}
