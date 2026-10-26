package stepfun

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func jwt(claims string) string {
	e := base64.RawURLEncoding.EncodeToString
	return e([]byte(`{"alg":"HS256"}`)) + "." + e([]byte(claims)) + ".sig"
}

// Response fields from CodexBar docs/stepfun.md / StepFunUsageFetcherTests.swift.
func TestRateWindows(t *testing.T) {
	token := jwt(`{"user_id":"u1"}`) + "..." + jwt(`{"device_id":"dev-123"}`)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"POST /api/step.openapi.devcenter.Dashboard/QueryStepPlanRateLimit": apitest.JSON(`{"status":1,
			"five_hour_usage_left_rate":0.75,"weekly_usage_left_rate":1,"five_hour_usage_reset_time":"1777528800","weekly_usage_reset_time":1778000000}`),
		"POST /api/step.openapi.devcenter.Dashboard/GetStepPlanStatus": apitest.JSON(`{"status":1,"subscription":{"name":"Plus"}}`),
	})
	res := apitest.Collect(t, p(), s.Env(token, nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.UsedPercent) != 25 || sess.ResetsAt == nil || sess.ResetsAt.Unix() != 1777528800 {
		t.Fatalf("session = %+v", sess)
	}
	if w := apitest.Limit(res, "weekly"); w == nil || apitest.Val(w.UsedPercent) != 0 {
		t.Fatalf("weekly = %+v", w)
	}
	if res.Accounts[0].PlanName != "Plus" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	h := s.Requests[0].Header
	if h.Get("oasis-webid") != "dev-123" || !strings.Contains(h.Get("Cookie"), "Oasis-Webid=dev-123") {
		t.Fatalf("headers = %v", h)
	}
}

func TestCreditPlan(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"POST /api/step.openapi.devcenter.Dashboard/QueryStepPlanRateLimit": apitest.JSON(`{"status":1,"plan_family":2,
			"five_hour_usage_left_rate":0,"weekly_usage_left_rate":0,"five_hour_usage_reset_time":"0","weekly_usage_reset_time":"0",
			"plan_credit_rate_limit":{"subscription_credit_left_rate":0.9641,"subscription_credit_reset_time":"1780000000",
			"credit_buckets":[{"credit_total":"400","credit_residual":"300"},{"credit_total":100,"credit_residual":100}]}}`),
		"POST /api/step.openapi.devcenter.Dashboard/GetStepPlanStatus": apitest.Status(500, `{}`),
	})
	res := apitest.Collect(t, p(), s.Env("plain-oasis-token", nil))
	c := apitest.Limit(res, "credits")
	if c == nil || !apitest.Near(apitest.Val(c.UsedPercent), 20) || c.ResetsAt == nil {
		t.Fatalf("credits = %+v", c)
	}
	if apitest.Limit(res, "session") != nil {
		t.Fatal("credit plan should not report rate windows")
	}
}

func TestAPIError(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"POST /api/step.openapi.devcenter.Dashboard/QueryStepPlanRateLimit": apitest.JSON(`{"status":0,"code":401,"message":"auth failed: oasis-token is embezzled"}`),
	})
	if _, err := p().Collect(t.Context(), s.Env("tok", nil)); err == nil || !strings.Contains(err.Error(), "embezzled") {
		t.Fatalf("err = %v", err)
	}
}
