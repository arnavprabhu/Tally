package sofya

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestSofya(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/auth/me": gktest.JSON(`{"email":"me@x.com","credits":42.5,"plan_credits":40,"purchased_credits":2.5,"is_free_tier":true,"credits_reset_at":"2026-11-01T00:00:00Z"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("sofya-key-1234", map[string]string{"base_url": srv.URL}))
	if a := res.Accounts[0]; a.Label != "me@x.com" || a.PlanName != "Free tier" {
		t.Fatalf("account %+v", a)
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 42.5 {
		t.Fatal("credits")
	}
	if gktest.Limit(t, res, "plan_credits").ResetsAt == nil {
		t.Fatal("reset")
	}
}
