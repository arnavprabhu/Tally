package alibaba

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Fixture from CodexBar Tests/CodexBarTests/AlibabaCodingPlanProviderTests.swift ("parses quota payload").
const quota = `{"data":{"codingPlanInstanceInfos":[{"planName":"Alibaba Coding Plan Pro"}],
 "codingPlanQuotaInfo":{"per5HourUsedQuota":52,"per5HourTotalQuota":1000,"per5HourQuotaNextRefreshTime":1700000300000,
 "perWeekUsedQuota":800,"perWeekTotalQuota":5000,"perWeekQuotaNextRefreshTime":1700100000000,
 "perBillMonthUsedQuota":1200,"perBillMonthTotalQuota":20000,"perBillMonthQuotaNextRefreshTime":1701000000000}},"status_code":0}`

func TestQuota(t *testing.T) {
	t.Setenv("ALIBABA_CODING_PLAN_QUOTA_URL", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"POST /data/api.json": apitest.JSON(quota)})
	res := apitest.Collect(t, p(), s.Env("sk-dashscope-123456", nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.Used) != 52 || apitest.Val(sess.Limit) != 1000 || sess.ResetsAt == nil || sess.ResetsAt.Unix() != 1700000300 {
		t.Fatalf("session = %+v", sess)
	}
	if w := apitest.Limit(res, "weekly"); w == nil || apitest.Val(w.UsedPercent) != 16 {
		t.Fatalf("weekly = %+v", w)
	}
	if m := apitest.Limit(res, "monthly"); m == nil || apitest.Val(m.Limit) != 20000 {
		t.Fatalf("monthly = %+v", m)
	}
	if res.Accounts[0].PlanName != "Alibaba Coding Plan Pro" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	seen := s.Requests[0]
	if seen.Host != "modelstudio.console.alibabacloud.com" || seen.Header.Get("X-DashScope-API-Key") != "sk-dashscope-123456" ||
		!strings.Contains(seen.Body, "sfm_codingplan_public_intl") || !strings.Contains(seen.Query, "currentRegionId=ap-southeast-1") {
		t.Fatalf("request = %+v", seen)
	}
}

func TestConsoleNeedLoginRetriesCN(t *testing.T) {
	t.Setenv("ALIBABA_CODING_PLAN_QUOTA_URL", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"POST /data/api.json": apitest.JSON(`{"code":"ConsoleNeedLogin","message":"need login","successResponse":false}`)})
	_, err := p().Collect(t.Context(), s.Env("sk-dashscope-123456", nil))
	if err == nil || !strings.Contains(err.Error(), "console session") {
		t.Fatalf("err = %v", err)
	}
	if len(s.Requests) != 2 || s.Requests[1].Host != "bailian.console.aliyun.com" {
		t.Fatalf("requests = %+v", s.Requests)
	}
}
