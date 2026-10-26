package lithosai

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLithosAI(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/me":            gktest.JSON(`{"user":{"email":"me@x.com"},"activeOrganization":{"id":"org_1","name":"Acme"}}`),
		"/api/billing":       gktest.JSON(`{"balanceNanos":5000000000,"hasCard":true,"onHold":false}`),
		"/api/billing/spend": gktest.JSON(`{"start":"2026-10-01","end":"2026-10-26","days":[{"day":"2026-10-25","nanos":1500000000},{"day":"2026-10-26","nanos":250000000}]}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("__Host-console_session=s; __Host-console_csrf=tok", map[string]string{"base_url": srv.URL}))
	if r := srv.Find("/api/billing"); r.Header.Get("X-Console-Csrf") != "tok" || r.Header.Get("X-Organization-Id") != "org_1" {
		t.Fatal("headers")
	}
	if res.Accounts[0].Label != "me@x.com · Acme" {
		t.Fatal("label")
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 5 {
		t.Fatal("balance")
	}
	if len(res.Events) != 2 || res.Events[0].CostUSD != 1.5 {
		t.Fatalf("events %+v", res.Events)
	}
}
