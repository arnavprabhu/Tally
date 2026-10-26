package aerostack

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestAerostack(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/billing/usage": gktest.JSON(`{"tier":"Pro","period":"2026-10","usage":{"ai_tokens":{"used":2500,"limit":10000}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("jwt-token-1234", map[string]string{"base_url": srv.URL}))
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 25 || l.ResetsAt == nil || l.ResetsAt.Month() != 11 || l.Unit != "tokens" {
		t.Fatalf("limit %+v", l)
	}
	if res.Accounts[0].PlanName != "Pro" {
		t.Fatal("plan")
	}
}
