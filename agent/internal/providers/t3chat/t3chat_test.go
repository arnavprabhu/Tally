package t3chat

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestT3Chat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "auth=1" || r.Header.Get("User-Agent") != "Captured/1" {
			w.WriteHeader(429)
			return
		}
		io.WriteString(w, "{\"json\":{\"0\":[[0],[null,0,0]]}}\n{\"json\":[0,0,[[{\"usageFourHourPercentage\":42,\"usageMonthPercentage\":7,\"usageFourHourNextResetAt\":1793040000000,\"subscription\":{\"productName\":\"pro\",\"currentPeriodEnd\":1793500000},\"usageBand\":\"low\"}]]]}\n")
	}))
	defer srv.Close()
	origin = srv.URL
	key := `curl '` + srv.URL + `/api/trpc/getCustomerData' -H 'user-agent: Captured/1' -H 'cookie: auth=1'`
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), key))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro" || *res.Limits[0].UsedPercent != 42 || res.Limits[0].ResetsAt.Unix() != 1793040000 || *res.Limits[1].UsedPercent != 7 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	_, err = collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "auth=1"))
	if err == nil {
		t.Fatal("expected challenge error")
	}
}
