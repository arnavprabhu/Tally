package chatbox

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestChatbox(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/license/detail/realtime": gktest.JSON(`{"data":{"name":"Chatbox AI Pro","status":"active",
			"unified_token_usage":300,"unified_token_limit":1000,
			"unified_token_usage_details":[{"type":"plan","token_usage":250,"token_limit":1000},{"type":"reward","token_usage":50,"token_limit":100}],
			"expansion_pack_usage":10,"expansion_pack_limit":100,"image_used_count":2,"image_total_quota":50,
			"token_expire_time":"2027-01-01T00:00:00Z","token_next_refresh_time":"2026-11-01T00:00:00Z"}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("license-key-1234", map[string]string{"base_url": srv.URL}))
	if srv.Find("/api/license/detail/realtime").Header.Get("Authorization") != "license-key-1234" {
		t.Fatal("auth")
	}
	if res.Accounts[0].PlanName != "Chatbox AI Pro" {
		t.Fatal("plan")
	}
	m := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(m.UsedPercent) != 25 || m.ResetsAt == nil {
		t.Fatalf("monthly %+v", m)
	}
	if gktest.Ptr(gktest.Limit(t, res, "topup").UsedPercent) != 10 || gktest.Ptr(gktest.Limit(t, res, "images").UsedPercent) != 4 {
		t.Fatal("topup/images")
	}
}
