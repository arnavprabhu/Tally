package minimax

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Fixtures from CodexBar Tests/CodexBarTests/MiniMaxCurrentTokenPlanResponseTests.swift.
const tokenPlan = `{"model_remains":[
 {"start_time":1782043200000,"end_time":1782057600000,"remains_time":7003536,"current_interval_total_count":0,"current_interval_usage_count":0,
  "model_name":"general","current_weekly_total_count":0,"current_weekly_usage_count":0,"weekly_start_time":1781452800000,"weekly_end_time":1782057600000,
  "weekly_remains_time":7003536,"current_interval_status":1,"current_interval_remaining_percent":100,"current_weekly_status":1,"current_weekly_remaining_percent":70},
 {"start_time":1781971200000,"end_time":1782057600000,"remains_time":7003536,"current_interval_total_count":0,"current_interval_usage_count":0,
  "model_name":"video","current_weekly_total_count":0,"current_weekly_usage_count":0,"current_interval_status":3,"current_interval_remaining_percent":100,
  "current_weekly_status":3,"current_weekly_remaining_percent":100}],
 "current_subscribe_title":"Token Plan Pro","base_resp":{"status_code":0,"status_msg":"success"}}`

func TestTokenPlan(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/token_plan/remains": apitest.JSON(tokenPlan)})
	res := apitest.Collect(t, p(), s.Env("sk-cp-minimax-1234", nil))
	if len(res.Limits) != 2 {
		t.Fatalf("limits = %+v", res.Limits)
	}
	w := apitest.Limit(res, "weekly")
	if w == nil || apitest.Val(w.UsedPercent) != 30 || w.ResetsAt == nil {
		t.Fatalf("weekly = %+v", w)
	}
	if l := res.Limits[0]; apitest.Val(l.UsedPercent) != 0 || l.Window == "weekly" {
		t.Fatalf("interval = %+v", l)
	}
	if res.Accounts[0].PlanName != "Token Plan Pro" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if got := s.Requests[0].Header.Get("Authorization"); got != "Bearer sk-cp-minimax-1234" {
		t.Fatalf("auth = %q", got)
	}
}

func TestLegacyCountsAndChinaRetry(t *testing.T) {
	legacy := `{"data":{"model_remains":[{"model_name":"MiniMax-M2","current_interval_total_count":1500,"current_interval_usage_count":1200,
	 "start_time":1782043200000,"end_time":1782061200000}],"base_resp":{"status_code":0}}}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/token_plan/remains": func(w http.ResponseWriter, r *http.Request) {
			apitest.Status(401, `{}`)(w, r)
		},
		"/v1/api/openplatform/coding_plan/remains": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Orig-Host") == "api.minimaxi.com" {
				apitest.JSON(legacy)(w, r)
				return
			}
			apitest.JSON(`{"base_resp":{"status_code":1004,"status_msg":"invalid api key"}}`)(w, r)
		},
	})
	res := apitest.Collect(t, p(), s.Env("sk-cp-minimax-1234", nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.Used) != 300 || apitest.Val(sess.Limit) != 1500 {
		t.Fatalf("session = %+v (all %+v)", sess, res.Limits)
	}
}
