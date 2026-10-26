package sailresearch

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestSailResearch(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v2/usage/summary": gktest.JSON(`{"object":"usage.summary","available":true,"has_metronome_customer":true,"balance_unavailable":false,"balance":12345,"period_spend":678,"effective_range":"30d"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("sail-key-1234", map[string]string{"base_url": srv.URL}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 123.45 {
		t.Fatal("balance")
	}
	if gktest.Ptr(gktest.Limit(t, res, "spend_30d").Used) != 6.78 {
		t.Fatal("spend")
	}
}
