package bifrost

import (
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestDuration(t *testing.T) {
	for in, want := range map[string]float64{"1h": 3600, "1d": 86400, "1M": 2592000, "1h30m": 5400, "bogus": 0, "": 0} {
		if got := duration(in); got != want {
			t.Errorf("duration(%q)=%v want %v", in, got, want)
		}
	}
}

func TestBifrost(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/governance/virtual-keys/quota": gktest.JSON(`{"virtual_key_name":"team-vk","is_active":true,
			"budgets":[{"id":"b1","source_name":"Team","max_limit":100,"current_usage":25,"reset_duration":"1h","last_reset":"2026-10-26T15:00:00Z"}],
			"rate_limits":[{"token_max_limit":1000,"token_current_usage":100,"token_reset_duration":"1h","token_last_reset":"2026-10-26T15:00:00Z"}],
			"provider_configs":[{"provider":"openai","budgets":[{"id":"b2","max_limit":10,"current_usage":5,"reset_duration":"1M"}]}]}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("vk-123456", map[string]string{"base_url": srv.URL}))
	if srv.Find("/api/governance/virtual-keys/quota").Header.Get("x-bf-vk") != "vk-123456" {
		t.Fatal("header")
	}
	if res.Accounts[0].Label != "team-vk" {
		t.Fatal("label")
	}
	h := gktest.Limit(t, res, "hourly")
	if gktest.Ptr(h.UsedPercent) != 25 || h.ResetsAt == nil || !h.ResetsAt.Equal(time.Date(2026, 10, 26, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("hourly %+v", h)
	}
	if gktest.Ptr(gktest.Limit(t, res, "tokens_0").UsedPercent) != 10 {
		t.Fatal("tokens")
	}
	if p := gktest.Limit(t, res, "provider_0_budget_b2"); gktest.Ptr(p.UsedPercent) != 50 || p.ResetsAt != nil {
		t.Fatalf("provider budget %+v", p)
	}
}
