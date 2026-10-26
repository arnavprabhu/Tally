package claudeplatform

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func serve(t *testing.T, failCost bool) (*httptest.Server, *[]string) {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("x-api-key") != "sk-ant-admin01-FAKE" || r.Header.Get("anthropic-version") != "2023-06-01" {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		file := ""
		switch r.URL.Path {
		case "/v1/organizations/me":
			file = "org.json"
		case "/v1/organizations/usage_report/messages":
			if q.Get("bucket_width") != "1d" || q.Get("group_by[]") != "model" || q.Get("starting_at") == "" {
				t.Errorf("messages query: %v", q)
			}
			file = "messages_p1.json"
			if q.Get("page") == "page_2" {
				file = "messages_p2.json"
			}
		case "/v1/organizations/cost_report":
			if failCost {
				w.WriteHeader(500)
				return
			}
			if q.Get("group_by[]") != "description" {
				t.Errorf("cost query: %v", q)
			}
			file = "cost.json"
		default:
			w.WriteHeader(404)
			return
		}
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}))
	old := baseURL
	baseURL = srv.URL
	t.Cleanup(func() { baseURL = old; srv.Close() })
	return srv, &paths
}

func env(srv *httptest.Server, key string) *core.Env {
	e := &core.Env{
		HTTP: srv.Client(), Now: time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC),
		Since: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Logf: func(string, ...any) {},
	}
	return e.WithAPIKey(key)
}

func TestCollect(t *testing.T) {
	srv, _ := serve(t, false)
	p := provider{}
	e := env(srv, "sk-ant-admin01-FAKE")
	if !p.Detect(e) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Replace {
		t.Error("Replace must be true")
	}
	if len(res.Accounts) != 1 || res.Accounts[0].Label != "Example Org" || res.Accounts[0].BillingMode != core.BillingAPI ||
		res.Accounts[0].AccountKey != core.AccountKey("00000000-0000-0000-0000-00000000abcd") {
		t.Errorf("account: %+v", res.Accounts)
	}
	got := map[string]core.UsageEvent{}
	for _, ev := range res.Events {
		if ev.Source != core.SourceBillingAPI || ev.Provider != "claudeplatform" || ev.AccountKey != res.Accounts[0].AccountKey {
			t.Errorf("event meta: %+v", ev)
		}
		got[ev.Time.Format("2006-01-02")+"|"+ev.Model] = ev
	}
	if len(res.Events) != 4 {
		t.Fatalf("events: %d %+v", len(res.Events), res.Events)
	}
	s := got["2026-10-24|claude-sonnet-4-5"]
	if s.Tokens != (core.Tokens{Input: 1000, CacheWrite: 500, CacheRead: 5000, Output: 400}) {
		t.Errorf("sonnet tokens: %+v", s.Tokens)
	}
	if math.Abs(s.CostUSD-2.0) > 1e-9 {
		t.Errorf("sonnet cost: %v", s.CostUSD)
	}
	if ws := got["2026-10-24|Web Search"]; math.Abs(ws.CostUSD-0.5) > 1e-9 {
		t.Errorf("web search cost: %+v", ws)
	}
	if h := got["2026-10-24|claude-haiku-4-5"]; h.Tokens.Output != 20 || h.CostUSD != 0 {
		t.Errorf("haiku: %+v", h)
	}
	if d2 := got["2026-10-25|claude-sonnet-4-5"]; d2.Tokens.Input != 7 || math.Abs(d2.CostUSD-0.015) > 1e-9 {
		t.Errorf("day2 (page 2): %+v", d2)
	}
	if !s.Time.Equal(time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("bucket time: %v", s.Time)
	}
}

func TestCostFailureEmitsNothing(t *testing.T) {
	srv, _ := serve(t, true)
	res, err := provider{}.Collect(context.Background(), env(srv, "sk-ant-admin01-FAKE"))
	if err == nil || !strings.Contains(err.Error(), "cost_report") {
		t.Fatalf("want cost_report error, got %v", err)
	}
	if res == nil || len(res.Events) != 0 {
		t.Fatalf("no events must be emitted when a report fails (Replace semantics): %+v", res)
	}
}

func TestRejectsNonAdminKey(t *testing.T) {
	srv, paths := serve(t, false)
	if _, err := (provider{}).Collect(context.Background(), env(srv, "sk-ant-api03-nope")); err == nil {
		t.Fatal("inference key should be rejected")
	}
	if len(*paths) != 0 {
		t.Error("no request should be made with a non-admin key")
	}
	if (provider{}).Detect(env(srv, "")) {
		t.Error("detect without key")
	}
}
