package kimi

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Count-based fixture from CodexBar docs/kimi.md ("Kimi Code API key" response).
const legacy = `{"usage":{"limit":"2048","used":"214","remaining":"1834","resetTime":"2026-01-09T15:23:13.716839300Z"},
 "limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},
 "detail":{"limit":"200","used":"139","remaining":"61","resetTime":"2026-01-06T13:33:02.717479433Z"}}],
 "user":{"membership":{"level":"LEVEL_INTERMEDIATE"}}}`

func TestLegacyCounts(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/coding/v1/usages": apitest.JSON(legacy)})
	res := apitest.Collect(t, p(), s.Env("kimi-key-1234567890", nil))
	w := apitest.Limit(res, "weekly")
	if w == nil || apitest.Val(w.Used) != 214 || apitest.Val(w.Limit) != 2048 || w.ResetsAt == nil {
		t.Fatalf("weekly = %+v", w)
	}
	sess := apitest.Limit(res, "session")
	if sess == nil || !apitest.Near(apitest.Val(sess.UsedPercent), 69.5) {
		t.Fatalf("session = %+v", sess)
	}
	if res.Accounts[0].PlanName != "Allegretto" || res.Accounts[0].BillingMode != core.BillingSubscription {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if s.Requests[0].Host != "api.kimi.com" {
		t.Fatalf("host = %s", s.Requests[0].Host)
	}
}

func TestRatioPoolsInternational(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/coding/v1/usages": apitest.JSON(
		`{"usages":{"limit_5h":{"used_ratio":0.25,"reset_time":"2026-01-06T13:33:02Z"},"limit_7d":{"used_ratio":0.5},
		  "limit_month_total":{"used_ratio":1.2}},"usage":{"limit":"100","used":"10"}}`)})
	res := apitest.Collect(t, p(), s.Env("kimi-key-1234567890", map[string]string{"region": "international"}))
	if l := apitest.Limit(res, "session"); l == nil || apitest.Val(l.UsedPercent) != 25 || l.ResetsAt == nil {
		t.Fatalf("session = %+v", l)
	}
	if l := apitest.Limit(res, "weekly"); l == nil || apitest.Val(l.UsedPercent) != 50 {
		t.Fatalf("weekly (ratio wins) = %+v", l)
	}
	if l := apitest.Limit(res, "monthly"); l == nil || apitest.Val(l.UsedPercent) != 100 {
		t.Fatalf("monthly = %+v", l)
	}
	if s.Requests[0].Host != "api.kimi.ai" {
		t.Fatalf("host = %s", s.Requests[0].Host)
	}
}
