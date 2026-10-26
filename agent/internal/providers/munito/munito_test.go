package munito

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestMunito(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/admin/v1/limits": gktest.JSON(`{"usage_tier":"tier-2","periods":[{"period":"day","spent_usd":"1.5","limit_usd":"10"},
			{"period":"month","spent_usd":"20","limit_usd":"100"},{"period":"week","spent_usd":"1"}]}`),
		"/admin/v1/organization": gktest.JSON(`{"id":"org_1","name":"Acme","status":"active"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("mun-key-1234", map[string]string{"base_url": srv.URL}))
	a := res.Accounts[0]
	if a.Label != "Acme" || a.AccountKey != core.AccountKey("munito:org:org_1") || a.PlanName != "tier-2" {
		t.Fatalf("account %+v", a)
	}
	if gktest.Ptr(gktest.Limit(t, res, "daily").UsedPercent) != 15 || gktest.Ptr(gktest.Limit(t, res, "monthly").UsedPercent) != 20 {
		t.Fatal("windows")
	}
	if len(res.Events) != 1 || res.Events[0].CostUSD != 20 {
		t.Fatalf("events %+v", res.Events)
	}
}
