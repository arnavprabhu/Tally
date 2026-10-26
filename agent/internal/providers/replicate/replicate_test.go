package replicate

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestReplicate(t *testing.T) {
	html := `<html><head><title>Billing</title></head><body>
<script id="react-component-props-billing" type="application/json">{"props":{"nav":[1,2],"page":{"account":{"kind":"organization","username":"acme"}}}}</script>
</body></html>`
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/account/billing": {Body: html, Header: map[string]string{"Content-Type": "text/html"}},
		"/api/organizations/acme/invoices": gktest.JSON(`{"invoices":[
			{"type":"monthly-usage","ended_before":"2026-09-01T00:00:00Z","total_cost_before_adjustments":"99.00"},
			{"type":"monthly-usage","ended_before":null,"started_at":"2026-10-01T00:00:00Z","total_cost_before_adjustments":"12.34"}]}`),
		"/api/organizations/acme/unused-credit": gktest.JSON(`{"unused_credit":"5.00"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("Cookie: sessionid=abc; csrftoken=x", map[string]string{"base_url": srv.URL}))
	if srv.Find("/account/billing").Header.Get("Cookie") != "sessionid=abc; csrftoken=x" {
		t.Fatal("cookie header")
	}
	if res.Accounts[0].Label != "acme" {
		t.Fatal("label")
	}
	if len(res.Events) != 1 || res.Events[0].CostUSD != 12.34 || res.Events[0].Time.Day() != 1 {
		t.Fatalf("events %+v", res.Events)
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 5 {
		t.Fatal("credit")
	}
}
