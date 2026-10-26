package manus

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestManus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sid" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"data":{"totalCredits":4200,"freeCredits":200,"proMonthlyCredits":4000,"periodicCredits":3000,"refreshCredits":100,"maxRefreshCredits":300,"nextRefreshTime":"2026-10-27T00:00:00Z"}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "a=1; session_id=sid; b=2"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limits) != 3 || *res.Limits[0].UsedPercent != 25 || *res.Limits[1].Used != 200 || res.Limits[1].ResetsAt == nil || *res.Limits[2].Limit != 4200 {
		t.Fatalf("%+v", res.Limits)
	}
	if token("bare") != "bare" {
		t.Fatal("bare token")
	}
}
