package raycast

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestRaycast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "__raycast_session=abc" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"remaining_balance_credits":"337.5","total_balance_credits":500,"next_credits_at":"2026-11-20T00:00:00Z","funding_subscription":{"tier":"pro_plus"}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "Cookie: other=1; __raycast_session=abc"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro+" || *res.Limits[0].UsedPercent != 32.5 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
}
