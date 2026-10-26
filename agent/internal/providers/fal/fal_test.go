package fal

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestFal(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/account/billing": gktest.JSON(`{"username":"acme","credits":{"current_balance":"12.50","currency":"USD"}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("fal-key-123456", map[string]string{"base_url": srv.URL}))
	if got := srv.Find("/v1/account/billing").Header.Get("Authorization"); got != "Key fal-key-123456" {
		t.Fatalf("auth header %q", got)
	}
	if res.Accounts[0].Label != "acme" {
		t.Fatalf("label %q", res.Accounts[0].Label)
	}
	l := gktest.Limit(t, res, "credits")
	if l.Limit == nil || *l.Limit != 12.5 || l.Used != nil || l.Unit != "usd" {
		t.Fatalf("limit %+v", l)
	}
}
