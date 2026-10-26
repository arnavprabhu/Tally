package grok

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Credits shape from CodexBar GrokCreditsProxyFetcher.swift / GrokCreditsProxyFetcherTests.
func billing(start, end time.Time) string {
	return `{"config":{"creditUsagePercent":42.5,"currentPeriod":{"start":"` + start.Format(time.RFC3339) +
		`","end":"` + end.Format(time.RFC3339) + `"},"prepaidBalance":{"val":"1234"}}}`
}

func TestAuthFileWeekly(t *testing.T) {
	now := time.Now().UTC()
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/billing":  apitest.JSON(billing(now.AddDate(0, 0, -2), now.AddDate(0, 0, 5))),
		"/v1/settings": apitest.JSON(`{"subscription_tier_display":"SuperGrok Heavy"}`),
	})
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".grok"), 0o700)
	auth := `{"https://auth.x.ai::client":{"key":"bearer-tok-abcdef","email":"me@example.com","expires_at":"` +
		now.Add(48*time.Hour).Format(time.RFC3339) + `"}}`
	os.WriteFile(filepath.Join(home, ".grok", "auth.json"), []byte(auth), 0o600)
	env := s.Env("", nil)
	env.Home = home
	if !p().Detect(env) {
		t.Fatal("Detect should see auth.json")
	}
	res := apitest.Collect(t, p(), env)
	w := apitest.Limit(res, "weekly")
	if w == nil || apitest.Val(w.UsedPercent) != 42.5 || w.ResetsAt == nil {
		t.Fatalf("weekly = %+v", w)
	}
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 12.34 {
		t.Fatalf("credits = %+v", c)
	}
	a := res.Accounts[0]
	if a.Label != "me@example.com" || a.PlanName != "SuperGrok Heavy" || a.PlanMonthlyUSD == nil || *a.PlanMonthlyUSD != 300 {
		t.Fatalf("account = %+v", a)
	}
	sb := s.Seen("/v1/billing")[0]
	if sb.Header.Get("Authorization") != "Bearer bearer-tok-abcdef" || sb.Header.Get("x-xai-token-auth") != "xai-grok-cli" {
		t.Fatalf("headers = %v", sb.Header)
	}
}

func TestExpiredAuthFile(t *testing.T) {
	s := apitest.NewServer(t, nil)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".grok"), 0o700)
	os.WriteFile(filepath.Join(home, ".grok", "auth.json"), []byte(`{"https://accounts.x.ai/sign-in":{"key":"k","expires_at":"2020-01-01T00:00:00Z"}}`), 0o600)
	env := s.Env("", nil)
	env.Home = home
	if _, err := p().Collect(t.Context(), env); err == nil {
		t.Fatal("expected expiry error")
	}
}

func TestManualTokenMonthly(t *testing.T) {
	now := time.Now().UTC()
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/billing": apitest.JSON(`{"config":{"onDemandCap":{"val":200},"onDemandUsed":{"val":50},
			"billingPeriodStart":"` + now.AddDate(0, 0, -10).Format(time.RFC3339) + `","billingPeriodEnd":"` + now.AddDate(0, 0, 20).Format(time.RFC3339) + `"}}`),
		"/v1/settings": apitest.Status(500, `{}`),
	})
	env := s.Env("pasted-bearer-1234567", nil)
	env.Home = t.TempDir()
	res := apitest.Collect(t, p(), env)
	if m := apitest.Limit(res, "monthly"); m == nil || apitest.Val(m.UsedPercent) != 25 {
		t.Fatalf("monthly = %+v", m)
	}
	if res.Accounts[0].PlanName != "SuperGrok" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}
