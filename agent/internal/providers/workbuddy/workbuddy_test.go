package workbuddy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestWorkBuddy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != ua(141) {
			w.WriteHeader(401) // simulate UA binding: only previous major accepted
			return
		}
		io.WriteString(w, `{"code":0,"data":{"SubscriptionPackageName":"Pro","Packages":[{"CapacityUnit":"credits","CycleTotalCapacity":"1000","CycleRemainCapacity":"750.5"},{"CapacityUnit":"minutes","CycleTotalCapacity":"5","CycleRemainCapacity":"5"}]}}`)
	}))
	defer srv.Close()
	origin = srv.URL
	env := idekit.TestEnv(t.TempDir(), srv.Client(), "a=1")
	env.Options["chrome_major"] = "142"
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro" || *res.Limits[0].Used != 249.5 || *res.Limits[0].Limit != 1000 {
		t.Fatalf("%+v", res.Limits)
	}
}
