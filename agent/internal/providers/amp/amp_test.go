package amp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const tierText = "Signed in as me@example.com (Acme)\n" +
	"Amp Free: 80% remaining today (resets daily)\n" +
	"Amp Pro Tier: agent usage $30.50 of $100 remaining, period 2026-10-15 to 2026-11-15, orb usage 6h of 10h a1.small orb hours remaining - resets upon renewal in 20 days\n" +
	"Individual credits: $12.34 remaining\n" +
	"Workspace Acme Corp: $1,000 remaining\n"

const legacyText = "\x1b[1mSigned in as me@example.com\x1b[0m\n" +
	"Amp Free: $5.25/$10 remaining (replenishes +$0.42/hour)\n" +
	"Subscription Plus: 75% other usage and 50% orb usage remaining - resets upon renewal in 1 month\n"

func limitsByWindow(r *core.Result) map[string]core.Limit {
	m := map[string]core.Limit{}
	for _, l := range r.Limits {
		m[l.Window] = l
	}
	return m
}

func TestParseTier(t *testing.T) {
	s, err := parseDisplayText(tierText, kittest.Now)
	if err != nil {
		t.Fatal(err)
	}
	r := s.result()
	a := r.Accounts[0]
	if a.Label != "me@example.com" || a.PlanName != "Amp Pro" || a.BillingMode != core.BillingSubscription {
		t.Errorf("acct %+v", a)
	}
	l := limitsByWindow(r)
	if *l["daily"].UsedPercent != 20 || l["daily"].ResetsAt == nil {
		t.Errorf("daily %+v", l["daily"])
	}
	if *l["monthly"].UsedPercent != 69.5 || *l["monthly"].Used != 69.5 || l["monthly"].ResetsAt == nil || l["monthly"].ResetsAt.Day() != 15 {
		t.Errorf("monthly %+v", l["monthly"])
	}
	if *l["monthly_orb"].UsedPercent != 40 {
		t.Errorf("orb %+v", l["monthly_orb"])
	}
	if *l["credits"].Limit != 12.34 || *l["credits_ws_acme_corp"].Limit != 1000 {
		t.Errorf("credits %+v", r.Limits)
	}
}

func TestParseLegacy(t *testing.T) {
	s, err := parseDisplayText(legacyText, kittest.Now)
	if err != nil {
		t.Fatal(err)
	}
	l := limitsByWindow(s.result())
	if *l["daily"].Used != 4.75 || *l["daily"].Limit != 10 {
		t.Errorf("free %+v", l["daily"])
	}
	if *l["monthly"].UsedPercent != 25 || *l["monthly_orb"].UsedPercent != 50 {
		t.Errorf("sub %+v", l)
	}
	if _, err := parseDisplayText("Please log in to continue", kittest.Now); err == nil {
		t.Error("expected signed-out error")
	}
}

func TestFetchDisplayText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer amp-tok" {
			_, _ = w.Write([]byte(`{"ok":false,"error":{"code":"auth-required","message":"x"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"displayText":"Signed in as me@example.com\nAmp Free: 50% remaining today"}}`))
	}))
	defer srv.Close()
	env := kittest.Env(t, t.TempDir())
	txt, err := fetchDisplayText(context.Background(), env, srv.URL, "amp-tok")
	if err != nil || txt == "" {
		t.Fatalf("%q %v", txt, err)
	}
	if _, err := fetchDisplayText(context.Background(), env, srv.URL, "bad"); err == nil {
		t.Error("expected auth error")
	}
}
