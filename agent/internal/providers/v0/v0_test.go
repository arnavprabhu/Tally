package v0

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestV0(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scope") != "proj" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/user/billing":
			io.WriteString(w, `{"billingType":"token","data":{"balance":{"total":20,"remaining":15},"billingCycle":{"start":1790000000000,"end":1793500000000},"onDemand":{"balance":3}}}`)
		case "/rate-limits":
			io.WriteString(w, `{"limit":100,"remaining":90,"reset":1793030000}`)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	env := idekit.TestEnv(t.TempDir(), srv.Client(), "k")
	env.Options["scope"] = "proj"
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limits) != 3 || *res.Limits[0].UsedPercent != 25 || *res.Limits[1].Limit != 3 || *res.Limits[2].UsedPercent != 10 {
		t.Fatalf("%+v", res.Limits)
	}
}
