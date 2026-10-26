package synthetic

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Fixture from CodexBar Tests/CodexBarTests/ProviderPluginParityTests.swift (synthetic).
const body = `{"plan":"Starter",
 "weeklyTokenLimit":{"nextRegenAt":"2026-04-17T05:19:30.000Z","percentRemaining":98.05884722222223,"maxCredits":"$36.00","remainingCredits":"$35.30","nextRegenCredits":"$0.72"},
 "rollingFiveHourLimit":{"nextTickAt":"2026-04-17T03:44:11.000Z","tickPercent":0.05,"remaining":600,"max":750,"limited":false},
 "search":{"hourly":{"limit":250,"requests":2,"renewsAt":"2026-04-17T04:30:01.494Z"}}}`

func TestQuotas(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v2/quotas": apitest.JSON(body)})
	res := apitest.Collect(t, p(), s.Env("syn-key-1234567890", nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || !apitest.Near(apitest.Val(sess.UsedPercent), 20) || sess.ResetsAt == nil || sess.ResetsAt.Unix() != 1776397451 {
		t.Fatalf("session = %+v", sess)
	}
	w := apitest.Limit(res, "weekly")
	if w == nil || !apitest.Near(apitest.Val(w.UsedPercent), 1.9411527777777735) {
		t.Fatalf("weekly = %+v", w)
	}
	wc := apitest.Limit(res, "weekly_credits")
	if wc == nil || !apitest.Near(apitest.Val(wc.Used), 0.7) || apitest.Val(wc.Limit) != 36 {
		t.Fatalf("weekly credits = %+v", wc)
	}
	if sh := apitest.Limit(res, "search_hourly"); sh == nil || !apitest.Near(apitest.Val(sh.UsedPercent), 0.8) {
		t.Fatalf("search = %+v", sh)
	}
	if res.Accounts[0].PlanName != "Starter" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}

func TestGenericArray(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v2/quotas": apitest.JSON(`[{"name":"Monthly messages","used":30,"limit":120}]`)})
	res := apitest.Collect(t, p(), s.Env("syn-key-1234567890", nil))
	if m := apitest.Limit(res, "monthly"); m == nil || apitest.Val(m.UsedPercent) != 25 {
		t.Fatalf("limits = %+v", res.Limits)
	}
}
