package aiand

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

// Fixture adapted from CodexBar's AiAndProviderTests (sanitized live /logs response).
func TestAiAnd(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/logs": gktest.JSON(`{"data":[
			{"id":"1","model":"fixture-model","input_tokens":170569,"output_tokens":248,"cached_tokens":170240,"cost":"0.70234400","currency":"usd","created_at":"2026-10-26 10:24:30.094374+00"},
			{"id":"2","model":"fixture-model","input_tokens":1200,"output_tokens":90,"cached_tokens":0,"cost":"0.10000000","currency":"USD","created_at":"2026-10-26 10:50:00+00"},
			{"id":"3","model":"other","input_tokens":10,"output_tokens":1,"cost":"5","currency":"jpy","created_at":"2026-10-25T09:00:00Z"}],
			"has_more":false}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("aiand-key-1234", map[string]string{"base_url": srv.URL}))
	if q := srv.Find("/logs").URL.Query(); q.Get("range") != "30days" {
		t.Fatal("range")
	}
	if len(res.Events) != 2 {
		t.Fatalf("events %+v", res.Events)
	}
	var fm = res.Events[1]
	if res.Events[0].Model == "fixture-model" {
		fm = res.Events[0]
	}
	if fm.Requests != 2 || fm.Tokens.CacheRead != 170240 || fm.Tokens.Input != 329+1200 || !gktest.Near(fm.CostUSD, 0.802344) || fm.Time.Hour() != 10 {
		t.Fatalf("event %+v", fm)
	}
}
