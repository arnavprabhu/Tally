package mistral

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Fixture copied from CodexBar Tests/CodexBarTests/MistralUsageParserTests.swift (novemberResponseJSON).
const november = `{"completion":{"models":{"mistral-large-latest::mistral-large-2411":{"input":[{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-large-2411","billing_display_name":"mistral-large-latest","billing_group":"input","timestamp":"2025-11-14","value":11121,"value_paid":11121}],"output":[{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-large-2411","billing_display_name":"mistral-large-latest","billing_group":"output","timestamp":"2025-11-14","value":1115,"value_paid":1115}]},"mistral-small-latest::mistral-small-2506":{"input":[{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_display_name":"mistral-small-latest","billing_group":"input","timestamp":"2025-11-14","value":20,"value_paid":20},{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_display_name":"mistral-small-latest","billing_group":"input","timestamp":"2025-11-24","value":100,"value_paid":100}],"output":[{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_display_name":"mistral-small-latest","billing_group":"output","timestamp":"2025-11-14","value":500,"value_paid":500},{"usage_type":"usage","event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_display_name":"mistral-small-latest","billing_group":"output","timestamp":"2025-11-24","value":2482,"value_paid":2482}]}}},"ocr":{"models":{}},"connectors":{"models":{}},"libraries_api":{"pages":{"models":{}},"tokens":{"models":{}}},"fine_tuning":{"training":{},"storage":{}},"audio":{"models":{}},"vibe_usage":0.0,"date":"2025-11-01T00:00:00Z","previous_month":"2025-10","next_month":"2025-12","start_date":"2025-11-01T00:00:00Z","end_date":"2025-11-30T23:59:59.999Z","currency":"EUR","currency_symbol":"\u20ac","prices":[{"event_type":"api_tokens","billing_metric":"mistral-large-2411","billing_group":"input","price":"0.0000017000"},{"event_type":"api_tokens","billing_metric":"mistral-large-2411","billing_group":"output","price":"0.0000051000"},{"event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_group":"input","price":"8.50E-8"},{"event_type":"api_tokens","billing_metric":"mistral-small-2506","billing_group":"output","price":"2.550E-7"}]}`

func TestUsageAndCredits(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/billing/v2/usage": apitest.JSON(november),
		"/api/billing/credits":  apitest.JSON(`{"wallet_amount":10,"credit_notes_amount":2,"ongoing_usage_balance":1,"currency":"EUR"}`),
	})
	res := apitest.Collect(t, p(), s.Env("Cookie: ory_session_abc=xyz; csrftoken=tok123; other=1", nil))
	var in, out int64
	var cost float64
	models := map[string]bool{}
	for _, e := range res.Events {
		in += e.Tokens.Input
		out += e.Tokens.Output
		cost += e.CostUSD
		models[e.Model] = true
		if e.Source != core.SourceBillingAPI {
			t.Fatalf("source = %s", e.Source)
		}
	}
	if in != 11121+120 || out != 1115+2982 || !models["mistral-large-latest"] || !models["mistral-small-latest"] {
		t.Fatalf("events = %+v", res.Events)
	}
	eur := 0.0189057 + 0.0056865 + 0.0000102 + 0.00076041
	if d := cost - eur*1.08; d > 1e-6 || d < -1e-6 {
		t.Fatalf("cost = %v want %v", cost, eur*1.08)
	}
	if len(res.Events) != 3 { // large@14, small@14, small@24
		t.Fatalf("buckets = %d", len(res.Events))
	}
	c := apitest.Limit(res, "credits")
	if c == nil || !apitest.Near(apitest.Val(c.Limit), 11*1.08) || !strings.Contains(c.Label, "EUR") {
		t.Fatalf("credits = %+v", c)
	}
	h := s.Seen("/api/billing/v2/usage")[0]
	if h.Header.Get("X-CSRFTOKEN") != "tok123" || !strings.Contains(h.Header.Get("Cookie"), "ory_session_abc=xyz") || !strings.Contains(h.Query, "month=") {
		t.Fatalf("request = %+v", h)
	}
}

func TestMissingOrySession(t *testing.T) {
	s := apitest.NewServer(t, nil)
	if _, err := p().Collect(t.Context(), s.Env("csrftoken=abc", nil)); err == nil {
		t.Fatal("expected error")
	}
}
