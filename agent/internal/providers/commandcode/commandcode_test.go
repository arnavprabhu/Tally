package commandcode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestCommandCodeAPIKeyFromFile(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".commandcode"), 0o700)
	os.WriteFile(filepath.Join(home, ".commandcode", "auth.json"), []byte(`{"apiKey":"user_123"}`), 0o600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user_123" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/alpha/billing/credits":
			io.WriteString(w, `{"credits":{"monthlyCredits":7.5,"purchasedCredits":0},"windowLimits":{"fiveHour":{"cap":2,"used":0.5,"resetAt":"2026-10-26T18:00:00Z"},"weekly":{"cap":5,"used":1}}}`)
		case "/alpha/billing/subscriptions":
			io.WriteString(w, `{"success":true,"data":{"planId":"individual-go-v1","status":"active","currentPeriodEnd":"2026-11-20T00:00:00Z"}}`)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	env := idekit.TestEnv(home, srv.Client(), "")
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Go" || *res.Accounts[0].PlanMonthlyUSD != 1 {
		t.Fatalf("%+v", res.Accounts)
	}
	if l := res.Limits[0]; *l.Used != 2.5 || *l.Limit != 10 || l.ResetsAt == nil {
		t.Fatalf("%+v", l)
	}
	if *res.Limits[1].UsedPercent != 25 || *res.Limits[2].UsedPercent != 20 {
		t.Fatalf("%+v", res.Limits)
	}
}

func TestCommandCodeCookie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/billing/credits" && r.Header.Get("Cookie") == sessionCookie+"=tok" {
			io.WriteString(w, `{"credits":{"monthlyCredits":3}}`)
			return
		}
		w.WriteHeader(401)
	}))
	defer srv.Close()
	apiBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "tok"))
	if err != nil || *res.Limits[0].Limit != 3 {
		t.Fatal(err, res)
	}
}
