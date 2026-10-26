package flora

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestFlora(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/v1/workspaces/ws_abc123/usage": gktest.JSON(`{"available_cost":88.5,"currency":"USD","balance_scope":"workspace",
			"spend":{"status":"available","total_cost":11.5,"classified_runs":7}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("flora-key-1234", map[string]string{"base_url": srv.URL, "workspace_id": "ws_abc123"}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 88.5 {
		t.Fatal("balance")
	}
	if len(res.Events) != 1 || res.Events[0].CostUSD != 11.5 || res.Events[0].Requests != 7 {
		t.Fatalf("events %+v", res.Events)
	}
}
