package poe

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestPoe(t *testing.T) {
	// 2026-10-26T14:10:00Z = 1793023800 (s); 14:50 = 1793026200; old entry 2026-08-01.
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/usage/current_balance": gktest.JSON(`{"current_point_balance":"120000"}`),
		"/usage/points_history": gktest.JSON(`{"data":[
			{"query_id":"q1","creation_time":1793023800000000,"bot_name":"Claude-Sonnet","cost_points":300,"cost_usd":"0.009","usage_type":"API"},
			{"query_id":"q2","creation_time":"2026-10-26T14:50:00Z","bot_name":"Claude-Sonnet","cost_points":100,"cost_usd":0.003},
			{"query_id":"q3","creation_time":"2026-08-01T00:00:00Z","bot_name":"Old","cost_points":1}],"has_more":false}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("poe-key-1234", map[string]string{"base_url": srv.URL}))
	if l := gktest.Limit(t, res, "credits"); gktest.Ptr(l.Limit) != 120000 || l.Unit != "credits" {
		t.Fatalf("balance %+v", l)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events %+v", res.Events)
	}
	ev := res.Events[0]
	if ev.Model != "Claude-Sonnet" || ev.Requests != 2 || !gktest.Near(ev.CostUSD, 0.012) || ev.Time.Hour() != 14 {
		t.Fatalf("event %+v", ev)
	}
}
