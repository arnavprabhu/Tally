package wayfinder

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestWayfinder(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/healthz":       gktest.JSON(`{"status":"ok","offline":false,"missing_keys":[]}`),
		"/router/models": gktest.JSON(`{"models":[{"name":"local"},{"name":"cloud"}],"dry_run":false}`),
		"/v1/savings": gktest.JSON(`{"priced":true,"requests":14,"tokens":9000,"realized":1.2,"baseline":2,"saved":0.8,"saved_pct":40,
			"by_route":{"local":{"requests":10,"saved":0.8,"tokens":6000},"cloud":{"requests":4,"saved":0,"tokens":3000}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("", map[string]string{"base_url": srv.URL}))
	if srv.Find("/v1/savings").URL.Query().Get("period") != "30d" {
		t.Fatal("period")
	}
	if res.Accounts[0].PlanName != "Local gateway · 2 models" {
		t.Fatalf("plan %q", res.Accounts[0].PlanName)
	}
	if gktest.Ptr(gktest.Limit(t, res, "requests_30d").Used) != 14 || gktest.Ptr(gktest.Limit(t, res, "spend_30d").Used) != 1.2 {
		t.Fatal("counters")
	}
}
