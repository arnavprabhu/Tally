package soniox

import (
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestSoniox(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/organization/balance":       gktest.JSON(`{"available_balance_usd":"18.20","invoice_billing_enabled":false}`),
		"/v1/organization/usage/monthly": gktest.JSON(`{"usage_usd":"4.80","monthly_budget_usd":"20.00","month":"2026-10"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("snx-key-123456", map[string]string{"base_url": srv.URL}))
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 24 || !l.ResetsAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("monthly %+v", l)
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 18.2 {
		t.Fatal("balance")
	}
	if len(res.Events) != 1 || res.Events[0].CostUSD != 4.8 {
		t.Fatalf("events %+v", res.Events)
	}
}
