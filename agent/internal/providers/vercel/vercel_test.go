package vercel

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestVercelCredits(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/credits": gktest.JSON(`{"balance":"95.50","total_used":"4.50"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("vck-key-123456", map[string]string{"base_url": srv.URL}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 95.5 {
		t.Fatal("balance")
	}
	if gktest.Ptr(gktest.Limit(t, res, "lifetime_spend").Used) != 4.5 {
		t.Fatal("lifetime")
	}
}

func TestVercelBudget(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v2/user": gktest.JSON(`{"user":{"id":"u1","email":"me@x.com"}}`),
		"/ai-gateway/budgets/list": gktest.JSON(`{"budgets":[{"scopeType":"user","scopeId":"u1","active":true,"archived":false,
			"limitAmount":50,"currentSpend":10,"refreshPeriod":"monthly"}]}`),
	})
	env := gktest.Env("", map[string]string{"api_base_url": srv.URL, "access_token": "tok-123456", "team_id": "team_x"})
	res := gktest.Collect(t, Provider, env)
	if res.Accounts[0].Label != "me@x.com" {
		t.Fatal("label")
	}
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 20 || l.ResetsAt == nil || l.ResetsAt.Month() != 11 {
		t.Fatalf("budget %+v", l)
	}
}
