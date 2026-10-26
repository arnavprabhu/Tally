package zai

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func clearEnv(t *testing.T) {
	for _, k := range []string{"Z_AI_REGION", "Z_AI_USAGE_SCOPE", "Z_AI_QUOTA_ENDPOINT", "Z_AI_QUOTA_URL", "Z_AI_MODEL_USAGE_ENDPOINT", "Z_AI_BALANCE_ENDPOINT"} {
		t.Setenv(k, "")
	}
}

// Fixtures from CodexBar Tests/CodexBarTests/ProviderPluginDetailsParityTests.swift (zaiQuota, zaiCreditQuota, zaiModelUsage).
func TestQuotaAndModelUsage(t *testing.T) {
	clearEnv(t)
	reset5h := time.Now().Add(2 * time.Hour).UnixMilli()
	quota := `{"code":200,"msg":"success","success":true,"data":{"planName":"Pro","limits":[
	  {"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":25,"nextResetTime":` + itoa(reset5h) + `},
	  {"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":9,"nextResetTime":1786291200000},
	  {"type":"TIME_LIMIT","unit":5,"number":1,"usage":1000,"currentValue":224,"remaining":776,"percentage":22,
	   "usageDetails":[{"modelCode":"search-prime","usage":210},{"modelCode":"web-reader","usage":14}]}]}}`
	h := time.Now().Add(-time.Hour)
	model := `{"code":200,"msg":"success","success":true,"data":{
	  "x_time":["` + h.Format("2006-01-02 15") + `:00","` + time.Now().Format("2006-01-02 15") + `:00"],
	  "modelDataList":[{"modelName":"glm-4.6","tokensUsage":[100,null]},{"modelName":"glm-4.5","tokensUsage":[50,25]}]}}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/monitor/usage/quota/limit": apitest.JSON(quota),
		"/api/monitor/usage/model-usage": apitest.JSON(model),
	})
	res := apitest.Collect(t, p(), s.Env("zai-key-1234567890", nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.UsedPercent) != 25 || sess.ResetsAt == nil {
		t.Fatalf("session = %+v", sess)
	}
	if w := apitest.Limit(res, "weekly"); w == nil || apitest.Val(w.UsedPercent) != 9 {
		t.Fatalf("weekly = %+v", w)
	}
	if m := apitest.Limit(res, "mcp_monthly"); m == nil || !apitest.Near(apitest.Val(m.UsedPercent), 22.4) || apitest.Val(m.Limit) != 1000 {
		t.Fatalf("mcp = %+v", m)
	}
	if res.Accounts[0].PlanName != "Pro" || res.Accounts[0].BillingMode != core.BillingSubscription {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if len(res.Events) != 3 {
		t.Fatalf("events = %+v", res.Events)
	}
	var total int64
	for _, e := range res.Events {
		total += e.Tokens.Input
		if e.Source != core.SourceProviderAPI {
			t.Fatalf("source = %s", e.Source)
		}
	}
	if total != 175 {
		t.Fatalf("total tokens = %d", total)
	}
	if q := s.Seen("/api/monitor/usage/model-usage")[0].Query; !strings.Contains(q, "startTime=") {
		t.Fatalf("query = %s", q)
	}
	if s.Requests[0].Host != "api.z.ai" {
		t.Fatalf("host = %s", s.Requests[0].Host)
	}
}

func TestCreditPlanCN(t *testing.T) {
	clearEnv(t)
	quota := `{"code":200,"msg":"success","success":true,"data":{"level":"lite","limits":[
	  {"type":"CREDIT_LIMIT","unit":3,"number":5,"usage":2000,"currentValue":100,"remaining":1900,"percentage":5,"nextResetTime":1786073946574},
	  {"type":"CREDIT_LIMIT","unit":6,"number":1,"usage":10000,"currentValue":1000,"remaining":9000,"percentage":10,"nextResetTime":1786660486998}]}}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/monitor/usage/quota/limit":                 apitest.JSON(quota),
		"/api/monitor/usage/model-usage":                 apitest.Status(500, `{}`),
		"/api/biz/account/query-customer-account-report": apitest.JSON(`{"success":true,"data":{"availableBalance":"50.00"}}`),
	})
	res := apitest.Collect(t, p(), s.Env("zai-key-1234567890", map[string]string{"region": "bigmodel-cn"}))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.Used) != 100 || apitest.Val(sess.Limit) != 2000 || sess.Unit != "credits" {
		t.Fatalf("session = %+v", sess)
	}
	if b := apitest.Limit(res, "credits"); b == nil || !apitest.Near(apitest.Val(b.Limit), 7) {
		t.Fatalf("balance = %+v", b)
	}
	if res.Accounts[0].PlanName != "Lite" {
		t.Fatalf("plan = %q", res.Accounts[0].PlanName)
	}
	if s.Requests[0].Host != "open.bigmodel.cn" {
		t.Fatalf("host = %s", s.Requests[0].Host)
	}
}

func TestQuotaError(t *testing.T) {
	clearEnv(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/monitor/usage/quota/limit": apitest.JSON(`{"code":401,"msg":"token expired","success":false}`)})
	if _, err := p().Collect(t.Context(), s.Env("zai-key-1234567890", nil)); err == nil || !strings.Contains(err.Error(), "token expired") {
		t.Fatalf("err = %v", err)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
