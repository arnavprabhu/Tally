package zed

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestEditorCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "42 tok" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"user":{"id":42,"github_login":"octo","name":"Octo"},
		 "plan":{"plan_v3":"zed_pro","has_overdue_invoices":false,
		  "usage":{"edit_predictions":{"used":120,"limit":{"limited":2000}}},
		  "subscription_period":{"started_at":"2026-10-01T00:00:00Z","ended_at":"2026-11-01T00:00:00Z"}}}`)
	}))
	defer srv.Close()
	usersMeURL = srv.URL
	env := idekit.TestEnv(t.TempDir(), srv.Client(), "42 tok")
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	a := res.Accounts[0]
	if a.Label != "octo" || a.PlanName != "Zed Pro" || *a.PlanMonthlyUSD != 10 {
		t.Fatalf("%+v", a)
	}
	l := res.Limits[0]
	if *l.Used != 120 || *l.Limit != 2000 || *l.UsedPercent != 6 || l.ResetsAt == nil {
		t.Fatalf("%+v", l)
	}
}

func TestBillingCookie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "zed.session=abc" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"plan":"zed_free","current_usage":{"edit_predictions":{"used":10,"limit":null},"token_spend":{"spend_in_cents":1234,"limit_in_cents":5000}}}`)
	}))
	defer srv.Close()
	billingURL = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "abc"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].BillingMode != "free" || len(res.Limits) != 2 {
		t.Fatalf("%+v", res)
	}
	if l := res.Limits[1]; *l.Used != 12.34 || *l.Limit != 50 {
		t.Fatalf("%+v", l)
	}
	if res.Limits[0].Limit != nil {
		t.Fatal("unlimited predictions should have no limit")
	}
}

func TestNoKeychainInDaemon(t *testing.T) {
	env := idekit.TestEnv(t.TempDir(), nil, "")
	env.Interactive = false
	if _, err := collect(context.Background(), env); err == nil {
		t.Fatal("expected missing credential")
	}
}
