package linkup

import (
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLinkup(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{"/v1/credits/balance": gktest.JSON(`{"balance": 4.25}`)})
	res := gktest.Collect(t, Provider, gktest.Env("lk-secret-abcd", map[string]string{"base_url": srv.URL}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 4.25 {
		t.Fatal("balance")
	}
	a := res.Accounts[0]
	if a.Label != "API key …abcd" || a.AccountKey == "" || strings.Contains(a.AccountKey, "secret") {
		t.Fatalf("account %+v", a)
	}
}
