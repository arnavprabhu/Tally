package openrouter

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

// Fixtures adapted from CodexBar Tests/CodexBarTests/ProviderPluginDetailsParityTests.swift
// and OpenRouterDiagnosticTests.swift.
const creditsJSON = `{"data":{"total_credits":100,"total_usage":40}}`
const keyJSON = `{"data":{"limit":20,"limit_remaining":15,"limit_reset":"monthly","usage":5,
 "usage_daily":1,"usage_weekly":2,"usage_monthly":4,"rate_limit":{"requests":120,"interval":"10s"}}}`

func p() core.Provider { pr, _ := core.Get(id); return pr }

func TestCreditsAndKeyLimit(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/credits": apitest.JSON(creditsJSON),
		"/api/v1/key":     apitest.JSON(keyJSON),
	})
	env := s.Env("sk-or-v1-abcdef123456", nil)
	res := apitest.Collect(t, p(), env)

	c := apitest.Limit(res, "credits")
	if c == nil || apitest.Val(c.Used) != 40 || apitest.Val(c.Limit) != 100 || c.Unit != "usd" {
		t.Fatalf("credits limit = %+v", c)
	}
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.UsedPercent) != 25 || m.ResetsAt == nil {
		t.Fatalf("monthly key limit = %+v", m)
	}
	if len(res.Accounts) != 1 || res.Accounts[0].Label != "key …3456" || res.Accounts[0].BillingMode != core.BillingAPI {
		t.Fatalf("account = %+v", res.Accounts)
	}
	if strings.Contains(res.Accounts[0].AccountKey, "abcdef") {
		t.Fatal("account key leaks key")
	}
	// no management key → today's key spend booked as one aggregate bucket
	if len(res.Events) != 1 || res.Events[0].CostUSD != 1 || !res.Replace {
		t.Fatalf("events = %+v", res.Events)
	}
	if got := s.Seen("/api/v1/credits")[0].Header.Get("Authorization"); got != "Bearer sk-or-v1-abcdef123456" {
		t.Fatalf("auth header = %q", got)
	}
}

func TestActivityWithManagementKey(t *testing.T) {
	now := time.Now().UTC()
	d1 := now.AddDate(0, 0, -2).Format("2006-01-02")
	d2 := now.AddDate(0, 0, -1).Format("2006-01-02")
	activity := `{"data":[
	 {"date":"` + d1 + `","model":"example/a","model_permaslug":"example/a-2026","endpoint_id":"e1","provider_name":"P","prompt_tokens":100,"completion_tokens":50,"reasoning_tokens":10,"requests":3,"usage":0.5,"byok_usage_inference":0.25},
	 {"date":"` + d2 + ` 00:00:00","model":"example/b","prompt_tokens":1,"completion_tokens":2,"requests":1,"usage":0.1}
	]}`
	latest := `{"data":[{"date":"` + d2 + `","model":"example/b","prompt_tokens":1,"completion_tokens":2,"requests":1,"usage":0.1}]}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/credits": apitest.JSON(creditsJSON),
		"/api/v1/key":     apitest.JSON(`{"data":{"limit":null,"usage":0,"is_management_key":true}}`),
		"/api/v1/activity": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("date") != "" {
				apitest.JSON(latest)(w, r)
				return
			}
			apitest.JSON(activity)(w, r)
		},
	})
	res := apitest.Collect(t, p(), s.Env("sk-or-mgmt-key-0000", nil))
	if len(res.Events) != 2 {
		t.Fatalf("events = %+v", res.Events)
	}
	a := res.Events[0]
	if a.Model != "example/a-2026" || a.Tokens.Input != 100 || a.Tokens.Output != 40 || a.Tokens.Reasoning != 10 ||
		a.Requests != 3 || !apitest.Near(a.CostUSD, 0.75) || a.Source != core.SourceBillingAPI {
		t.Fatalf("event a = %+v", a)
	}
	b := res.Events[1]
	if b.Model != "example/b" || b.Requests != 1 || !apitest.Near(b.CostUSD, 0.1) {
		t.Fatalf("event b (deduped) = %+v", b)
	}
	if !res.Replace {
		t.Fatal("Replace should be true")
	}
}

func TestAllFail(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/credits": apitest.Status(401, `{}`),
		"/api/v1/key":     apitest.Status(401, `{}`),
	})
	_, err := p().Collect(t.Context(), s.Env("bad-key-123456789", nil))
	if err == nil || strings.Contains(err.Error(), "bad-key") {
		t.Fatalf("err = %v", err)
	}
}
