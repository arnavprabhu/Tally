package chutes

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Fixtures from CodexBar Tests/CodexBarTests/ChutesProviderTests.swift.
const subUsage = `{"subscription":{"active":true,"plan_name":"Pro","current_period_end":"2026-07-01T00:00:00Z"},
 "monthly":{"used":250,"limit":1000,"resets_at":"2026-07-01T00:00:00Z","unit":"credits"},
 "rolling_window":{"requests":40,"limit":100,"window_minutes":240,"reset_at":"2026-06-13T18:00:00Z","unit":"requests"}}`

func TestSubscriptionUsage(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/users/me/subscription_usage": apitest.JSON(subUsage)})
	res := apitest.Collect(t, p(), s.Env("cpk-chutes-key-1234", nil))
	r := apitest.Limit(res, "rolling_4h")
	if r == nil || apitest.Val(r.UsedPercent) != 40 || r.Unit != "requests" || r.ResetsAt == nil {
		t.Fatalf("rolling = %+v", r)
	}
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.UsedPercent) != 25 || apitest.Val(m.Limit) != 1000 {
		t.Fatalf("monthly = %+v", m)
	}
	if res.Accounts[0].PlanName != "Pro" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}

func TestQuotaFallback(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/users/me/subscription_usage": apitest.JSON(`{"subscription":{"active":false,"status":"free"}}`),
		"/users/me/quotas":             apitest.JSON(`[{"chute_id":"0","is_default":true,"quota":100}]`),
		"/users/me/quota_usage/0":      apitest.JSON(`{"quota":100,"used":10}`),
	})
	res := apitest.Collect(t, p(), s.Env("cpk-chutes-key-1234", nil))
	if len(res.Limits) == 0 || apitest.Val(res.Limits[0].UsedPercent) != 10 {
		t.Fatalf("limits = %+v", res.Limits)
	}
	if res.Accounts[0].PlanName != "No active subscription" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}

func TestRejected(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/users/me/subscription_usage": apitest.Status(401, `{}`)})
	if _, err := p().Collect(t.Context(), s.Env("cpk-chutes-key-1234", nil)); err == nil {
		t.Fatal("expected error")
	}
}
