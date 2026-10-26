package copilot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const eventsJSONL = `{"type":"session.start","data":{"sessionId":"sess-9","version":1,"context":{"cwd":"/Users/x/code/app"}},"id":"e0","timestamp":"2026-10-26T10:00:00.000Z"}
{"type":"session.model_change","data":{"newModel":"claude-sonnet-4.5"},"id":"e1","timestamp":"2026-10-26T10:00:01.000Z"}
{"type":"user.message","data":{"content":"secret"},"id":"e2","timestamp":"2026-10-26T10:00:02.000Z"}
{"type":"assistant.usage","data":{"model":"claude-sonnet-4.5","inputTokens":1200,"outputTokens":300,"cacheReadTokens":1000,"cacheWriteTokens":0,"reasoningTokens":100},"id":"e3","timestamp":"2026-10-26T10:00:05.000Z"}
{"type":"assistant.usage","data":{"inputTokens":50,"outputTokens":5},"id":"e4","timestamp":"2026-10-26T10:01:00.000Z"}
{"type":"session.shutdown","data":{"modelMetrics":{"claude-sonnet-4.5":{"requests":{"count":2},"usage":{"inputTokens":1250,"outputTokens":305}}}},"id":"e5","timestamp":"2026-10-26T10:02:00.000Z"}
`

const shutdownOnly = `{"type":"session.start","data":{"sessionId":"sess-8","context":{"cwd":"/Users/x/other"}},"id":"e0","timestamp":"2026-10-26T09:00:00.000Z"}
{"type":"session.shutdown","data":{"modelMetrics":{"gpt-5":{"requests":{"count":3,"cost":3},"usage":{"inputTokens":900,"outputTokens":90,"cacheReadTokens":100,"cacheWriteTokens":0}}}},"id":"e5","timestamp":"2026-10-26T09:30:00.000Z"}
`

func TestParseEvents(t *testing.T) {
	evs, err := parseEvents(strings.NewReader(eventsJSONL), "dir")
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("events %d (shutdown must not double count)", len(evs))
	}
	e := evs[0]
	if e.Tokens.Input != 200 || e.Tokens.CacheRead != 1000 || e.Tokens.Output != 200 || e.Tokens.Reasoning != 100 ||
		e.Project != "app" || e.DedupeKey != "copilot:sess-9:e3" {
		t.Errorf("e %+v", e)
	}
	if evs[1].Model != "claude-sonnet-4.5" {
		t.Errorf("model fallback %q", evs[1].Model)
	}
	evs, _ = parseEvents(strings.NewReader(shutdownOnly), "dir")
	if len(evs) != 1 || evs[0].Requests != 3 || evs[0].Tokens.Input != 800 || evs[0].Project != "other" {
		t.Errorf("shutdown fallback %+v", evs)
	}
}

func TestCollectStoreAndState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := filepath.Join(home, ".copilot")
	kittest.SQL(t, filepath.Join(dir, "session-store.db"),
		`CREATE TABLE sessions (id TEXT PRIMARY KEY, cwd TEXT)`,
		`CREATE TABLE assistant_usage_events (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL, turn_index INTEGER, model TEXT NOT NULL, input_tokens INTEGER, output_tokens INTEGER, cache_read_tokens INTEGER, cache_write_tokens INTEGER, reasoning_tokens INTEGER, created_at TEXT)`,
		`INSERT INTO sessions VALUES ('sess-9','/Users/x/code/app')`,
		`INSERT INTO assistant_usage_events (session_id, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, created_at) VALUES ('sess-9','gpt-5',100,10,20,0,0,'2026-10-26 10:00:00')`,
	)
	// sess-9 is in the store → its events.jsonl is skipped; sess-8 isn't.
	kittest.Write(t, filepath.Join(dir, "session-state", "sess-9", "events.jsonl"), eventsJSONL)
	kittest.Write(t, filepath.Join(dir, "session-state", "sess-8", "events.jsonl"), shutdownOnly)
	env := kittest.Env(t, home)
	if !(provider{}).Detect(env) {
		t.Fatal("not detected")
	}
	evs, err := collectLogs(context.Background(), env, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("events %+v", evs)
	}
	if evs[0].Tokens.Input != 80 || evs[0].Project != "app" {
		t.Errorf("db event %+v", evs[0])
	}
}

func TestQuota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token gho_testtoken1234567" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/copilot_internal/user":
			_, _ = w.Write([]byte(`{"copilot_plan":"individual","quota_reset_date":"2026-11-01","quota_snapshots":{
				"premium_interactions":{"entitlement":300,"remaining":240,"percent_remaining":80,"quota_id":"premium_interactions"},
				"chat":{"entitlement":0,"remaining":0,"unlimited":true,"quota_id":"chat"}}}`))
		case "/user":
			_, _ = w.Write([]byte(`{"id":42,"login":"octo"}`))
		}
	}))
	defer srv.Close()
	acct, limits, err := fetchQuota(context.Background(), kittest.Env(t, t.TempDir()), srv.URL, "gho_testtoken1234567")
	if err != nil {
		t.Fatal(err)
	}
	if acct.Label != "octo" || acct.AccountKey == "" || acct.PlanName != "Copilot Individual" || *acct.PlanMonthlyUSD != 10 {
		t.Errorf("acct %+v", acct)
	}
	if len(limits) != 1 || limits[0].Window != "premium" || *limits[0].UsedPercent != 20 || *limits[0].Used != 60 || limits[0].ResetsAt == nil {
		t.Errorf("limits %+v", limits)
	}
}

func TestFreePlanQuotas(t *testing.T) {
	u := usageResponse{CopilotPlan: "free", MonthlyQuotas: map[string]float64{"chat": 50, "completions": 2000}, LimitedUserQuotas: map[string]float64{"chat": 40, "completions": 1000}}
	ls := limitsFrom(u, "")
	if len(ls) != 2 || *ls[0].UsedPercent != 50 || *ls[1].UsedPercent != 20 {
		t.Errorf("free %+v", ls)
	}
}

func TestTokenSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	kittest.Write(t, filepath.Join(home, ".config", "gh", "hosts.yml"), "github.com:\n    user: octo\n    oauth_token: gho_fromghhosts12345\n    git_protocol: https\n")
	env := kittest.Env(t, home)
	if tok, _ := resolveToken(context.Background(), env); tok != "gho_fromghhosts12345" {
		t.Errorf("gh hosts token %q", tok)
	}
	kittest.Write(t, filepath.Join(home, ".config", "github-copilot", "apps.json"), `{"github.com:Iv1.abc":{"user":"octo","oauth_token":"ghu_pluginToken12345"}}`)
	if tok, _ := resolveToken(context.Background(), env); tok != "ghu_pluginToken12345" {
		t.Errorf("plugin token %q", tok)
	}
}
