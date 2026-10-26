package llmproxy

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLLMProxy(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/quota-stats": gktest.JSON(`{"providers":{
			"gemini":{"credential_count":2,"active_count":1,"total_requests":10,"approx_cost":0.5,
				"tokens":{"input_cached":1,"input_uncached":9,"output":5},
				"quota_groups":{"pro":{"remaining_percent":40,"reset_time":"2026-10-27T00:00:00Z"}}},
			"openai":{"credential_count":1,"active_count":1,"total_requests":3,"tokens":{"output":2},
				"quota_groups":[{"remaining_percent":90}]}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("proxy-key-1234", map[string]string{"base_url": srv.URL}))
	q := gktest.Limit(t, res, "quota")
	if gktest.Ptr(q.UsedPercent) != 60 || q.ResetsAt == nil {
		t.Fatalf("quota %+v", q)
	}
	if gktest.Ptr(gktest.Limit(t, res, "requests_total").Used) != 13 || gktest.Ptr(gktest.Limit(t, res, "tokens_total").Used) != 17 {
		t.Fatal("counters")
	}
}
