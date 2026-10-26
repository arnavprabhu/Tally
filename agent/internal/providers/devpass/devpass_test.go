package devpass

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestDevPass(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"devPlan":"pro","usage":"12.50","limit":null,"devPlanCreditsUsed":"30","devPlanCreditsLimit":"60","devPlanCreditsRemaining":"30","devPlanPremiumCreditsUsed":"5","devPlanPremiumWeeklyLimit":"20","devPlanPremiumWeekResetsAt":"2026-10-30T00:00:00Z"}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "DevPass Pro" || len(res.Limits) != 3 || *res.Limits[0].UsedPercent != 50 || *res.Limits[1].UsedPercent != 25 || *res.Limits[2].Used != 12.5 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if _, err := parse(map[string]any{"data": map[string]any{"devPlan": "weird"}}); err == nil {
		t.Fatal("bad plan accepted")
	}
}
