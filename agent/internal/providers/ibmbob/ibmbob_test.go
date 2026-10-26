package ibmbob

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestIBMBob(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Apikey key1" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/admin/v1/profile":
			io.WriteString(w, `{"instances":[{"instance_id":"i1","instance_name":"Main","user_id":"u1","plan_name":"Pro","refresh_at":"2026-11-01T00:00:00Z","teams":[{"id":"t1","name":"Core","budget_limit":500}]}]}`)
		case "/admin/v1/teams/t1/users/u1":
			if r.Header.Get("x-team-id") != "t1" {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"usage":125}`)
		}
	}))
	defer srv.Close()
	baseURL, allowAnyHost = srv.URL, true
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "key1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro" || *res.Limits[0].UsedPercent != 25 || res.Limits[0].ResetsAt == nil {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	allowAnyHost = false
	if _, err := regionalBase("evil.example.com"); err == nil {
		t.Fatal("untrusted host accepted")
	}
	if b, err := regionalBase("eu-de.bob.ibm.com"); err != nil || b != "https://api.eu-de.bob.ibm.com" {
		t.Fatal(b, err)
	}
}
