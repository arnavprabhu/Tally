package zenmux

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestZenMux(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/v1/management/subscription/detail": gktest.JSON(`{"success":true,"data":{"plan":{"tier":"pro","expires_at":"2026-12-01T00:00:00Z"},
			"account_status":"healthy",
			"quota_5_hour":{"usage_percentage":0.25,"max_flows":100,"used_flows":25,"remaining_flows":75,"resets_at":"2026-10-26T18:00:00Z"},
			"quota_7_day":{"usage_percentage":0.5,"max_flows":1000,"used_flows":500,"remaining_flows":500}}}`),
		"/api/v1/management/payg/balance": gktest.JSON(`{"success":true,"data":{"currency":"usd","total_credits":9.5}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("zm-mgmt-1234", map[string]string{"base_url": srv.URL}))
	if res.Accounts[0].PlanName != "Pro plan" {
		t.Fatalf("plan %q", res.Accounts[0].PlanName)
	}
	s := gktest.Limit(t, res, "session")
	if gktest.Ptr(s.UsedPercent) != 25 || s.ResetsAt == nil {
		t.Fatalf("session %+v", s)
	}
	if gktest.Ptr(gktest.Limit(t, res, "weekly").UsedPercent) != 50 || gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 9.5 {
		t.Fatal("weekly/credits")
	}
}
