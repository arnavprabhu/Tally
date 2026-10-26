package ollama

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shape from CodexBar Resources/Plugins/ollama-api.js / OllamaAPIBalanceTests.
func TestBalance(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/balance": apitest.JSON(
		`{"purchased":{"balance_usd":"12.50"},"included":{"allowance_usd":20,"balance_usd":15,"period":{"until":"2026-11-01T00:00:00Z"}}}`)})
	res := apitest.Collect(t, p(), s.Env("ollama-key-12345678", nil))
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 12.5 {
		t.Fatalf("credits = %+v", c)
	}
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.UsedPercent) != 25 || m.ResetsAt == nil || m.ResetsAt.Month() != 11 {
		t.Fatalf("monthly = %+v", m)
	}
	if res.Accounts[0].BillingMode != core.BillingSubscription {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if s.Requests[0].Host != "ollama.com" {
		t.Fatalf("host = %s", s.Requests[0].Host)
	}
}

func TestUnauthorized(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/balance": apitest.Status(401, `{}`)})
	if _, err := p().Collect(t.Context(), s.Env("ollama-key-12345678", nil)); err == nil {
		t.Fatal("expected error")
	}
}
