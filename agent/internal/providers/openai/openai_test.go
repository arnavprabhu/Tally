package openai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestCollect(t *testing.T) {
	now := time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)
	d1 := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC).Unix()
	d2 := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC).Unix()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-admin-test" {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		calls = append(calls, r.URL.Path+"?group_by="+q.Get("group_by")+"&page="+q.Get("page")+"&project="+q.Get("project_ids"))
		switch r.URL.Path {
		case "/v1/organization/costs":
			if q.Get("page") == "" {
				fmt.Fprintf(w, `{"object":"page","data":[{"object":"bucket","start_time":%d,"end_time":%d,"results":[
					{"object":"organization.costs.result","amount":{"value":1.25,"currency":"usd"},"line_item":"gpt-4o-2024-08-06, input"},
					{"object":"organization.costs.result","amount":{"value":0.75,"currency":"usd"},"line_item":"gpt-4o-2024-08-06, output"}]}],
					"has_more":true,"next_page":"p2"}`, d1, d2)
				return
			}
			fmt.Fprintf(w, `{"object":"page","data":[{"object":"bucket","start_time":%d,"end_time":%d,"results":[
				{"object":"organization.costs.result","amount":{"value":"0.5","currency":"usd"},"line_item":null}]}],"has_more":false,"next_page":null}`, d2, d2+86400)
		case "/v1/organization/usage/completions":
			fmt.Fprintf(w, `{"object":"page","data":[{"object":"bucket","start_time":%d,"end_time":%d,"results":[
				{"object":"organization.usage.completions.result","input_tokens":1000,"output_tokens":200,"input_cached_tokens":400,"num_model_requests":3,"model":"gpt-4o-2024-08-06"},
				{"object":"organization.usage.completions.result","input_tokens":0,"output_tokens":0,"input_cached_tokens":0,"num_model_requests":0,"model":"idle"}]}],
				"has_more":false,"next_page":null}`, d1, d2)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL

	env := (&core.Env{Now: now, HTTP: srv.Client(), Options: map[string]string{"org_name": "Acme", "project_id": "proj_1"}}).WithAPIKey("sk-admin-test")
	p := &Provider{}
	if !p.Detect(env) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Replace || len(res.Accounts) != 1 || res.Accounts[0].Label != "Acme" || res.Accounts[0].BillingMode != core.BillingAPI {
		t.Fatalf("account/replace: %+v", res)
	}
	var billed float64
	var tok core.Tokens
	reqs := 0
	for _, e := range res.Events {
		if e.AccountKey != res.Accounts[0].AccountKey {
			t.Fatal("account key mismatch")
		}
		switch e.Source {
		case core.SourceBillingAPI:
			billed += e.CostUSD
			if e.Time.Unix() == d1 && e.Model != "gpt-4o-2024-08-06" {
				t.Fatalf("line item → model: %q", e.Model)
			}
		case core.SourceProviderAPI:
			tok.Add(e.Tokens)
			reqs += e.Requests
		}
	}
	if billed != 2.5 {
		t.Fatalf("billed = %v", billed)
	}
	if tok != (core.Tokens{Input: 600, CacheRead: 400, Output: 200}) || reqs != 3 {
		t.Fatalf("tokens %+v reqs %d", tok, reqs)
	}
	if !strings.Contains(strings.Join(calls, " "), "page=p2") || !strings.Contains(calls[0], "project=proj_1") {
		t.Fatalf("pagination/project not used: %v", calls)
	}
	// throttled second call: no new HTTP requests
	n := len(calls)
	if _, err := p.Collect(context.Background(), env); err != nil || len(calls) != n {
		t.Fatalf("expected throttled cached result (calls %d→%d)", n, len(calls))
	}
}

func TestUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv.Close()
	baseURL = srv.URL
	env := (&core.Env{Now: time.Now(), HTTP: srv.Client()}).WithAPIKey("sk-proj-x")
	if _, err := (&Provider{}).Collect(context.Background(), env); err == nil || !strings.Contains(err.Error(), "Admin") {
		t.Fatalf("want admin-key error, got %v", err)
	}
}

func TestWindowStart(t *testing.T) {
	now := time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)
	env := &core.Env{Now: now, Since: now.AddDate(0, 0, -90)}
	if got := windowStart(env, 3); !got.Equal(time.Date(2026, 7, 28, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("first run start %v", got)
	}
	env.Since = now.Add(-time.Hour)
	if got := windowStart(env, 3); !got.Equal(time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("incremental start %v", got)
	}
}
