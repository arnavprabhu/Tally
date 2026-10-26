package tavily

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestTavily(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/usage": gktest.JSON(`{"key":{"usage":150,"limit":1000},"account":{"current_plan":"Researcher","plan_usage":500,"plan_limit":2000,"paygo_usage":0,"paygo_limit":0}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("tvly-key-1234", map[string]string{"base_url": srv.URL}))
	if res.Accounts[0].PlanName != "Researcher" {
		t.Fatal("plan")
	}
	if gktest.Ptr(gktest.Limit(t, res, "monthly").UsedPercent) != 25 {
		t.Fatal("plan pct")
	}
	if gktest.Ptr(gktest.Limit(t, res, "key").UsedPercent) != 15 {
		t.Fatal("key pct")
	}
	if len(res.Limits) != 2 {
		t.Fatalf("limits %d", len(res.Limits))
	}
}
