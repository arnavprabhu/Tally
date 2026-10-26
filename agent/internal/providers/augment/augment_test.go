package augment

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const cliOut = "\x1b[1mAccount\x1b[0m\n  Plan: Developer (4,000 credits / month)\n  1,250 remaining · 2,750 / 4,000 credits used\n  Current billing cycle ends 11/15/2026\n"

func TestAuggieCLI(t *testing.T) {
	findCLI = func(*core.Env) string { return "/bin/auggie" }
	runCLI = func(context.Context, string) (string, error) { return cliOut, nil }
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	l := res.Limits[0]
	if *l.Used != 2750 || *l.Limit != 4000 || l.ResetsAt == nil || res.Accounts[0].PlanName != "4000 credits/month" {
		t.Fatalf("%+v %+v", l, res.Accounts)
	}
	if _, err := parseCLI("Authentication failed, run auggie login"); err == nil {
		t.Fatal("expected auth error")
	}
}

func TestAugmentWeb(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "_session=abc" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/credits":
			io.WriteString(w, `{"usageUnitsRemaining":600,"usageUnitsConsumedThisBillingCycle":400}`)
		case "/api/subscription":
			io.WriteString(w, `{"planName":"Indie","billingPeriodEnd":"2026-11-01T00:00:00Z","email":"me@aug.dev"}`)
		}
	}))
	defer srv.Close()
	webBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "abc"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "me@aug.dev" || *res.Limits[0].UsedPercent != 40 || *res.Limits[0].Limit != 1000 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
}
