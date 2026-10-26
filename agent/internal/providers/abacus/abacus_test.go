package abacus

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestAbacus(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/_getOrganizationComputePoints": gktest.JSON(`{"success":true,"result":{"totalComputePoints":20000,"computePointsLeft":15000}}`),
		"POST /api/_getBillingInfo":          gktest.JSON(`{"success":true,"result":{"nextBillingDate":"2026-11-15T00:00:00Z","currentTier":"Pro"}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("session=abc", map[string]string{"base_url": srv.URL}))
	a := res.Accounts[0]
	if a.PlanName != "Pro" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account %+v", a)
	}
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 25 || l.ResetsAt == nil || l.ResetsAt.Day() != 15 {
		t.Fatalf("limit %+v", l)
	}
}

func TestAbacusExpired(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/_getOrganizationComputePoints": gktest.JSON(`{"success":false,"error":"Session expired"}`),
	})
	if _, err := Provider.Collect(t.Context(), gktest.Env("session=abc", map[string]string{"base_url": srv.URL})); err == nil {
		t.Fatal("expected error")
	}
}
