package futureagi

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestFutureAGI(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/usage/v2/usage-overview/": gktest.JSON(`{"status":true,"result":{"billing_period_start":"2026-10-01","billing_period_end":"2026-11-01",
			"plan_display_name":"Free","total_estimated_cost":1.25,"dimensions":[
			{"key":"ai_credits","display_name":"AI credits","display_unit":"credits","current_usage":30,"free_allowance":100},
			{"key":"gateway_requests","display_name":"Gateway requests","display_unit":"requests","current_usage":5,"free_allowance":0}]}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("fi-key-123456:fi-secret", map[string]string{"base_url": srv.URL}))
	req := srv.Find("/usage/v2/usage-overview/")
	if req.Header.Get("x-api-key") != "fi-key-123456" || req.Header.Get("X-Secret-Key") != "fi-secret" {
		t.Fatal("headers")
	}
	if gktest.Ptr(gktest.Limit(t, res, "ai_credits").UsedPercent) != 30 || len(res.Limits) != 1 {
		t.Fatalf("limits %+v", res.Limits)
	}
	if res.Accounts[0].PlanName != "Free" || res.Events[0].CostUSD != 1.25 {
		t.Fatal("plan/cost")
	}
}
