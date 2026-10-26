package mimo

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

const cookie = "api-platform_serviceToken=svc; userId=12345; api-platform_ph=x"

// Payload shapes from CodexBar MiMoUsageFetcher.swift / MiMoProviderTests.swift.
func TestBalanceAndTokenPlan(t *testing.T) {
	t.Setenv("MIMO_API_URL", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/balance":          apitest.JSON(`{"code":0,"message":"ok","data":{"balance":"25.50","currency":"USD","cashBalance":"20.50","giftBalance":"5.00"}}`),
		"/api/v1/tokenPlan/detail": apitest.JSON(`{"code":0,"data":{"planCode":"standard","currentPeriodEnd":"2026-11-30 23:59:59","expired":false}}`),
		"/api/v1/tokenPlan/usage":  apitest.JSON(`{"code":0,"data":{"monthUsage":{"percent":0.2,"items":[{"name":"tokens","used":20000,"limit":100000,"percent":0.2}]}}}`),
	})
	res := apitest.Collect(t, p(), s.Env(cookie, nil))
	b := apitest.Limit(res, "credits")
	if b == nil || apitest.Val(b.Limit) != 25.5 || !strings.Contains(b.Label, "granted $5.00") {
		t.Fatalf("balance = %+v", b)
	}
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.UsedPercent) != 20 || m.ResetsAt == nil || m.ResetsAt.Month() != 11 {
		t.Fatalf("monthly = %+v", m)
	}
	a := res.Accounts[0]
	if a.PlanName != "standard" || a.BillingMode != core.BillingSubscription || a.AccountKey == "" {
		t.Fatalf("account = %+v", a)
	}
}

func TestCNYAndNoPlan(t *testing.T) {
	t.Setenv("MIMO_API_URL", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/balance": apitest.JSON(`{"code":0,"data":{"balance":"100","currency":"CNY"}}`),
	})
	res := apitest.Collect(t, p(), s.Env(cookie, nil))
	if b := apitest.Limit(res, "credits"); b == nil || !apitest.Near(apitest.Val(b.Limit), 14) {
		t.Fatalf("balance = %+v", b)
	}
}

func TestMissingCookies(t *testing.T) {
	s := apitest.NewServer(t, nil)
	if _, err := p().Collect(t.Context(), s.Env("foo=bar", nil)); err == nil {
		t.Fatal("expected error")
	}
}
