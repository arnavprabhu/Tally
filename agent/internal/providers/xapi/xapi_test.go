package xapi

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestXAPI(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/me":                      gktest.JSON(`{"account":{"id":123456}}`),
		"/api/accounts/123456/credits": gktest.JSON(`{"credits":{"balance":4.5},"freeCredits":{"balance":0.5}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("auth_token=a; ct0=csrf1", map[string]string{"base_url": srv.URL}))
	if srv.Find("/api/me").Header.Get("X-CSRF-Token") != "csrf1" {
		t.Fatal("csrf")
	}
	if res.Accounts[0].AccountKey != core.AccountKey("xapi:account:123456") {
		t.Fatal("account key")
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 5 {
		t.Fatal("balance")
	}
}
