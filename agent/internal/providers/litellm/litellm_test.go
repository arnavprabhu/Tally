package litellm

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLiteLLMUser(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/key/info": gktest.JSON(`{"info":{"user_id":"fixture+user","team_id":"fixture-team","spend":3}}`),
		"/user/info": gktest.JSON(`{"user_id":"fixture+user","user_info":{"user_id":"fixture+user","user_email":"dev@x.com","spend":12,"max_budget":100,
			"budget_reset_at":"2026-11-01T00:00:00Z"},"teams":[{"team_id":"fixture-team","team_alias":"Core","spend":30,"max_budget":60}]}`),
		"/user/daily/activity": gktest.JSON(`{"results":[{"date":"2026-10-25","breakdown":{"models":{
			"gpt-4o":{"metrics":{"spend":0.5,"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"api_requests":2}},
			"claude":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6,"api_requests":1}}}}],
			"metadata":{"page":1,"total_pages":1,"has_more":false}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("sk-litellm-1234", map[string]string{"base_url": srv.URL + "/v1"}))
	if res.Accounts[0].Label != "dev@x.com" {
		t.Fatalf("label %q", res.Accounts[0].Label)
	}
	if gktest.Ptr(gktest.Limit(t, res, "budget").UsedPercent) != 12 || gktest.Ptr(gktest.Limit(t, res, "team_budget").UsedPercent) != 50 {
		t.Fatal("budgets")
	}
	if len(res.Events) != 2 || !res.Replace {
		t.Fatalf("events %+v", res.Events)
	}
	for _, ev := range res.Events {
		if ev.Model == "gpt-4o" && (ev.Tokens.Input != 20 || ev.Tokens.Output != 10 || ev.Requests != 2 || ev.CostUSD != 0.5) {
			t.Fatalf("gpt-4o %+v", ev)
		}
	}
}

func TestLiteLLMSpendReportFallback(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/key/info":          {Status: 403, Body: `{"error":"forbidden"}`},
		"/key/spend/report":  {Status: 404, Body: `{}`},
		"/user/spend/report": gktest.JSON(`[{"total_cost":1.25},{"total_cost":2}]`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("sk-litellm-1234", map[string]string{"base_url": srv.URL}))
	if len(res.Events) != 1 || res.Events[0].CostUSD != 3.25 || res.Events[0].Time.Day() != 1 {
		t.Fatalf("events %+v", res.Events)
	}
}
