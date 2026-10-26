package deepinfra

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shapes from CodexBar Resources/Plugins/deepinfra.js / DeepInfraPluginTests.swift.
func TestBalanceAndMonth(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/payment/checklist": apitest.JSON(`{"recent":2.5,"stripe_balance":-12.5,"limit":50,"suspended":false}`),
		"/payment/usage":     apitest.JSON(`{"initial_month":"2026-01","months":[{"period":"2026-09","total_cost":100},{"period":"2026-10","total_cost":321}]}`),
	})
	res := apitest.Collect(t, p(), s.Env("di-token-1234567890", nil))
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 10 {
		t.Fatalf("credits = %+v", c)
	}
	if b := apitest.Limit(res, "billing_cycle"); b == nil || apitest.Val(b.UsedPercent) != 5 {
		t.Fatalf("cycle = %+v", b)
	}
	if len(res.Events) != 1 || !apitest.Near(res.Events[0].CostUSD, 3.21) || res.Events[0].Time.Day() != 1 {
		t.Fatalf("events = %+v", res.Events)
	}
	if got := s.Seen("/payment/checklist")[0].Query; got != "compute_owed=true" {
		t.Fatalf("query = %s", got)
	}
}

func TestOwed(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/payment/checklist": apitest.JSON(`{"recent":5,"stripe_balance":1,"suspended":true,"suspend_reason":"unpaid"}`),
		"/payment/usage":     apitest.JSON(`{"months":[]}`),
	})
	res := apitest.Collect(t, p(), s.Env("di-token-1234567890", nil))
	if o := apitest.Limit(res, "owed"); o == nil || apitest.Val(o.Used) != 6 {
		t.Fatalf("owed = %+v", o)
	}
	if res.Events[0].CostUSD != 5 {
		t.Fatalf("events = %+v", res.Events)
	}
}

func TestForbidden(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/payment/checklist": apitest.Status(403, `{}`)})
	if _, err := p().Collect(t.Context(), s.Env("di-token-1234567890", nil)); err == nil {
		t.Fatal("expected error")
	}
}
