package factory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestSessions(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".factory", "sessions", "-Users-x-proj")
	kittest.Write(t, filepath.Join(dir, "abc.jsonl"), `{"type":"session_start","id":"abc","title":"secret","cwd":"/Users/x/proj","version":2}
{"type":"message","id":"m1","timestamp":"2026-10-26T11:00:00.000Z","message":{"role":"user","content":[{"type":"text","text":"secret"}]}}
{"type":"message","id":"m2","timestamp":"2026-10-26T11:30:00.000Z","message":{"role":"assistant","content":[]}}
`)
	kittest.Write(t, filepath.Join(dir, "abc.settings.json"), `{"model":"claude-opus-4-1","tokenUsage":{"inputTokens":1000,"outputTokens":400,"cacheCreationTokens":50,"cacheReadTokens":9000,"thinkingTokens":100,"factoryCredits":3}}`)
	kittest.Write(t, filepath.Join(dir, "empty.settings.json"), `{"model":"x","tokenUsage":{"inputTokens":0,"outputTokens":0}}`)
	env := kittest.Env(t, home)
	if !(provider{}).Detect(env) {
		t.Fatal("not detected")
	}
	res, err := provider{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events %+v", res.Events)
	}
	e := res.Events[0]
	if e.Project != "proj" || e.Model != "claude-opus-4-1" || e.Tokens.Output != 300 || e.Tokens.Reasoning != 100 ||
		e.Tokens.CacheRead != 9000 || e.DedupeKey != "factory:abc" || e.Time.Hour() != 11 || e.Time.Minute() != 30 {
		t.Errorf("event %+v", e)
	}
}

func TestLimitsTokenRate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fk-test" || r.Header.Get("x-factory-client") != "web-app" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/app/auth/me":
			_, _ = w.Write([]byte(`{"organization":{"id":"org1","name":"Acme","subscription":{"factoryTier":"pro","orbSubscription":{"plan":{"name":"Pro Monthly"}}}},"userProfile":{"id":"u1","email":"me@acme.dev"}}`))
		case "/api/billing/limits":
			_, _ = w.Write([]byte(`{"usesTokenRateLimitsBilling":true,"extraUsageBalanceCents":1250,"limits":{
				"standard":{"fiveHour":{"usedPercent":30,"secondsRemaining":600},"weekly":{"usedPercent":10,"windowEnd":"2026-11-01T00:00:00Z"},"monthly":{"usedPercent":55,"windowEnd":"2026-10-01T00:00:00Z"}},
				"core":{"fiveHour":{"usedPercent":0},"weekly":{"usedPercent":0},"monthly":{"usedPercent":0}}}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	acct, limits, err := fetchLimits(context.Background(), kittest.Env(t, t.TempDir()), endpoints{api: srv.URL, app: srv.URL}, "fk-test")
	if err != nil {
		t.Fatal(err)
	}
	if acct.Label != "me@acme.dev" || acct.PlanName != "Factory Pro - Pro Monthly" {
		t.Errorf("acct %+v", acct)
	}
	got := map[string]float64{}
	for _, l := range limits {
		if l.UsedPercent != nil {
			got[l.Window] = *l.UsedPercent
		} else {
			got[l.Window] = *l.Limit
		}
	}
	// monthly window expired without secondsRemaining → treated as reset (0)
	if len(limits) != 4 || got["session"] != 30 || got["weekly"] != 10 || got["monthly"] != 0 || got["credits"] != 12.5 {
		t.Errorf("limits %v", got)
	}
}

func TestLimitsLegacyUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/app/auth/me":
			_, _ = w.Write([]byte(`{"userProfile":{"id":"u1","email":"me@acme.dev"}}`))
		case "/api/billing/limits":
			_, _ = w.Write([]byte(`{"usesTokenRateLimitsBilling":false}`))
		case "/api/organization/subscription/usage":
			if r.URL.Query().Get("userId") != "u1" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"usage":{"endDate":1793577600000,"standard":{"userTokens":5000000,"totalAllowance":20000000,"usedRatio":0.25},"premium":{"userTokens":0,"totalAllowance":0}}}`))
		}
	}))
	defer srv.Close()
	_, limits, err := fetchLimits(context.Background(), kittest.Env(t, t.TempDir()), endpoints{api: srv.URL, app: srv.URL}, "Cookie: wos-session=abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(limits) != 1 || *limits[0].UsedPercent != 25 || *limits[0].Limit != 20000000 || limits[0].ResetsAt == nil {
		t.Errorf("limits %+v", limits)
	}
}
