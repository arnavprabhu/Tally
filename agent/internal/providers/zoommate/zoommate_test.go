package zoommate

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestZoomMate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/":
			if r.Header.Get("Cookie") != "zm=1" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"data":{"nak":"minted","user_profile":{"email":"me@zoom.test"}}}`)
		case "/credits/status":
			if r.Header.Get("Authorization") != "Bearer minted" && r.Header.Get("Authorization") != "Bearer cap" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"data":{"credit_status":{"budget_cap":200,"used_credit":50,"cycle_end_date":1793500000000}}}`)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "zm=1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "me@zoom.test" || *res.Limits[0].UsedPercent != 25 || res.Limits[0].ResetsAt == nil {
		t.Fatalf("%+v", res)
	}
	key := `curl 'https://ai.zoom.us/ai-computer/api/v1/credits/status' -H 'authorization: Bearer cap'`
	if _, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), key)); err != nil {
		t.Fatal(err)
	}
}
