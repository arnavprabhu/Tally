package warp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestWarp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer wk-1" || r.Header.Get("User-Agent") != "Warp/1.0" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"data":{"user":{"__typename":"UserOutput","user":{
		 "requestLimitInfo":{"isUnlimited":false,"nextRefreshTime":"2026-11-01T00:00:00Z","requestLimit":1500,"requestsUsedSinceLastRefresh":300},
		 "bonusGrants":[{"requestCreditsGranted":100,"requestCreditsRemaining":40,"expiration":"2027-01-01T00:00:00Z"}],
		 "workspaces":[{"bonusGrantsInfo":{"grants":[{"requestCreditsGranted":50,"requestCreditsRemaining":50}]}}]}}}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "wk-1"))
	if err != nil {
		t.Fatal(err)
	}
	if l := res.Limits[0]; *l.UsedPercent != 20 || l.ResetsAt == nil {
		t.Fatalf("%+v", l)
	}
	if l := res.Limits[1]; *l.Used != 60 || *l.Limit != 150 {
		t.Fatalf("%+v", l)
	}
	if _, err := parse(map[string]any{"errors": []any{map[string]any{"message": "bad"}}}, ""); err == nil {
		t.Fatal("graphql error ignored")
	}
}
