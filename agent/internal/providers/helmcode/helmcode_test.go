package helmcode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestHelmcode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "sess=1" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/usage/quota":
			io.WriteString(w, `{"periodStart":"2026-10-01","models":[{"model":"glm-4.6","cap":1000000,"tokensUsed":250000},{"model":"kimi-k2","cap":500000,"tokensUsed":400000,"periodEnd":"2026-11-01T00:00:00Z"},{"model":"premium-x","cap":100,"tokensUsed":1,"windowHours":5},{"model":"free","cap":0,"tokensUsed":5}]}`)
		case "/api/billing":
			io.WriteString(w, `{"subscription":{"premium":false}}`)
		case "/api/billing/credits":
			io.WriteString(w, `{"balanceMicros":12500000,"currency":"eur"}`)
		}
	}))
	defer srv.Close()
	apiOverride = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "Cookie: sess=1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limits) != 3 || res.Limits[0].Window != "monthly" || *res.Limits[0].UsedPercent != 80 || res.Limits[1].Window != "monthly:glm-4.6" {
		t.Fatalf("%+v", res.Limits)
	}
	if res.Limits[1].ResetsAt.Month() != 11 || *res.Limits[2].Limit != 12.5 {
		t.Fatalf("%+v", res.Limits)
	}
}
