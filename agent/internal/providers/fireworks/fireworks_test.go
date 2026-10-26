package fireworks

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shapes from CodexBar Resources/Plugins/fireworks.js / FireworksUsageFetcherTests.swift.
func TestDiscoveryAndDailySpend(t *testing.T) {
	t.Setenv("FIREWORKS_ACCOUNT_SLUG", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/accounts": apitest.JSON(`{"accounts":[{"name":"accounts/my-team"}]}`),
		"/v1/accounts/my-team/billing/summary": apitest.JSON(`{"lineItems":[
			{"totalCost":{"units":"1","nanos":500000000,"currencyCode":"USD"}},
			{"totalCost":{"units":"0","nanos":250000000,"currencyCode":"USD"}},
			{"totalCost":null}]}`),
	})
	res := apitest.Collect(t, p(), s.Env("fw-key-1234567890", nil))
	if len(res.Events) != 2 {
		t.Fatalf("events = %+v", res.Events)
	}
	for _, e := range res.Events {
		if !apitest.Near(e.CostUSD, 1.75) || e.Source != core.SourceBillingAPI || e.Time.Hour() != 0 {
			t.Fatalf("event = %+v", e)
		}
	}
	if res.Accounts[0].Label != "my-team" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if q := s.Seen("/v1/accounts/my-team/billing/summary")[0].Query; !strings.Contains(q, "startTime=") || !strings.Contains(q, "endTime=") {
		t.Fatalf("query = %s", q)
	}
}

func TestMultipleAccounts(t *testing.T) {
	t.Setenv("FIREWORKS_ACCOUNT_SLUG", "")
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/accounts": apitest.JSON(`{"accounts":[{"accountId":"a"},{"accountId":"b"}]}`),
	})
	_, err := p().Collect(t.Context(), s.Env("fw-key-1234567890", nil))
	if err == nil || !strings.Contains(err.Error(), "multiple accounts") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfiguredSlugEmpty(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/accounts/acme/billing/summary": apitest.JSON(`{"lineItems":[]}`),
	})
	res := apitest.Collect(t, p(), s.Env("fw-key-1234567890", map[string]string{"account_slug": "acme"}))
	if len(res.Events) != 2 || res.Events[0].CostUSD != 0 {
		t.Fatalf("events = %+v", res.Events)
	}
}
