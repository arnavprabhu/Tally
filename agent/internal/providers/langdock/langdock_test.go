package langdock

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLangdock(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/trpc/usageSettings.getPersonalUsage": gktest.JSON(`[{"result":{"data":{"json":{"hasIncludedUsageLimits":true,"planUsage":{
			"sessionUsageLimitsEnabled":true,"sessionUsagePercent":42.5,"sessionResetsAt":"2026-10-26T18:00:00.000Z",
			"weeklyUsagePercent":110,"weeklyResetsAt":"2026-11-02T00:00:00.000Z"}}}}}]`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("auth_token=abc", map[string]string{"base_url": srv.URL}))
	if q := srv.Find("/api/trpc/usageSettings.getPersonalUsage").URL.Query(); q.Get("batch") != "1" || q.Get("input") == "" {
		t.Fatal("query")
	}
	if s := gktest.Limit(t, res, "session"); gktest.Ptr(s.UsedPercent) != 42.5 || s.ResetsAt == nil {
		t.Fatalf("session %+v", s)
	}
	if gktest.Ptr(gktest.Limit(t, res, "weekly").UsedPercent) != 110 {
		t.Fatal("weekly overage preserved")
	}
}
