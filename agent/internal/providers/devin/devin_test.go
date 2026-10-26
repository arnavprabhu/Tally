package devin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestDevin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/org_abc/billing/quota/usage" || r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("x-cog-org-id") != "org_abc" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"daily_percentage":0.25,"daily_reset_at":"2026-10-27T00:00:00Z","weekly_percentage":40,"weekly_reset_at":1793500000,"plan_name":"core","overage_balance_cents":500}`)
	}))
	defer srv.Close()
	apiBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "org_abc Bearer tok"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Core" || *res.Limits[0].UsedPercent != 25 || *res.Limits[1].UsedPercent != 40 || *res.Limits[2].Limit != 5 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if tok, org := parseCredential("Authorization: Bearer xyz"); tok != "xyz" || org != "" {
		t.Fatal(tok, org)
	}
	if p, _, ok := findWindow(map[string]any{"quota": map[string]any{"weekly": map[string]any{"used": 3, "limit": 12}}}, func(k string) bool { return k == "weekly" }); !ok || p != 25 {
		t.Fatal(p)
	}
}
