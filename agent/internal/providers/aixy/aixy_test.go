package aixy

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestAixy(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/usage": gktest.JSON(`{"object":"key.usage","currency":"USD","as_of":"2026-10-26T15:00:00Z",
			"key":{"id":"key_1","name":"laptop","project_id":"p1","project_name":"Tally"},
			"budgets":[{"id":"b1","scope":"project","interval":"monthly","enforcement":"hard","shared":true,"limit_usd":"50",
				"applies_to":[{"api_key_id":"key_1","project_id":"p1"}],"spend_status":"available",
				"availability":{"status":"available","spent_usd":10,"reserved_usd":2.5,"remaining_usd":37.5},
				"starts_at":"2026-10-01T00:00:00Z","resets_at":"2026-11-01T00:00:00Z"}],
			"usage":{"window":"7d","requests":10,"total_tokens":1000,"attributed_requests":10,"partial_requests":0,"spend_usd":4}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("aixy-key-1234", map[string]string{"base_url": srv.URL + "/v1"}))
	if res.Accounts[0].Label != "laptop · Tally" {
		t.Fatalf("label %q", res.Accounts[0].Label)
	}
	l := gktest.Limit(t, res, "monthly_project_b1")
	if gktest.Ptr(l.UsedPercent) != 25 || l.ResetsAt == nil {
		t.Fatalf("budget %+v", l)
	}
	if gktest.Ptr(gktest.Limit(t, res, "spend_7d").Used) != 4 {
		t.Fatal("spend")
	}
}
