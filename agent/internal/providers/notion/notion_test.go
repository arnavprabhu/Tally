package notion

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestNotion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if idekit.CookieValue(r.Header.Get("Cookie"), "token_v2") != "tv2" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v3/getSpaces":
			io.WriteString(w, `{"user-1":{"notion_user":{"user-1":{"value":{"value":{"id":"user-1","email":"me@corp.com"}}}},
			  "space":{"s-a":{"value":{"value":{"id":"s-a","name":"Personal","subscription_tier":"plus"}}},
			           "s-b":{"value":{"value":{"id":"s-b","name":"Corp","subscription_tier":"business"}}}}}}`)
		case "/api/v3/getCreditRateLimitStatus":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["spaceId"] != "s-b" {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"status":"ok","enforcement":"preview","resetsInSeconds":3600,"window":{"used":20,"limit":100,"window":"6h"},"billingPeriodWindow":{"used":300,"limit":1000,"periodEndMs":1793500000000}}`)
		}
	}))
	defer srv.Close()
	origin = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "tv2"))
	if err != nil {
		t.Fatal(err)
	}
	a := res.Accounts[0]
	if a.Label != "me@corp.com" || a.PlanName != "Business" {
		t.Fatalf("%+v", a)
	}
	if *res.Limits[0].UsedPercent != 20 || res.Limits[0].ResetsAt == nil || *res.Limits[1].UsedPercent != 30 {
		t.Fatalf("%+v", res.Limits)
	}
	if _, err := parseUsage(map[string]any{"status": "not_applicable"}, nil, "", "", idekit.TestEnv("", nil, "").Now); err == nil {
		t.Fatal("not_applicable should error")
	}
}
