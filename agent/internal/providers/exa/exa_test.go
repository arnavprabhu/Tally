package exa

import (
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestExa(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/team-management/api-keys/key_abc/usage": gktest.JSON(`{"total_cost_usd":3.75,"period":{"start":"2026-10-01T00:00:00.000Z","end":"2026-10-26T15:30:00.000Z"}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("svc-key-1234", map[string]string{"base_url": srv.URL, "api_key_id": "key_abc"}))
	req := srv.Find("/team-management/api-keys/key_abc/usage")
	if req.Header.Get("x-api-key") != "svc-key-1234" || req.URL.Query().Get("start_date") != "2026-10-01T00:00:00.000Z" {
		t.Fatalf("request %v %v", req.Header, req.URL.RawQuery)
	}
	if len(res.Events) != 1 || !res.Replace {
		t.Fatalf("events %+v", res.Events)
	}
	ev := res.Events[0]
	if ev.CostUSD != 3.75 || ev.Source != core.SourceBillingAPI || !ev.Time.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("event %+v", ev)
	}
}
