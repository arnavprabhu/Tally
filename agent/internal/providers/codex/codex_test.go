package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

type memCache struct{ calls int }

func (m *memCache) Events(path string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	m.calls++
	return parse()
}

func u(in, cached, out, reason int64) map[string]any {
	return map[string]any{"input_tokens": in, "cached_input_tokens": cached, "cache_write_input_tokens": 0,
		"output_tokens": out, "reasoning_output_tokens": reason, "total_tokens": in + out}
}

func line(ts, typ string, payload map[string]any) string {
	b, _ := json.Marshal(map[string]any{"timestamp": ts, "type": typ, "payload": payload})
	return string(b)
}

func meta(id, parent, cwd string) string {
	p := map[string]any{"id": id, "cwd": cwd, "creator_account_id": "acct-1", "base_instructions": "x"}
	if parent != "" {
		p["forked_from_id"] = parent
	}
	return line("2026-10-20T10:00:00.000Z", "session_meta", p)
}

func tc(ts string, total, last map[string]any) string {
	return line(ts, "event_msg", map[string]any{"type": "token_count",
		"info":        map[string]any{"total_token_usage": total, "last_token_usage": last, "model_context_window": 1},
		"rate_limits": map[string]any{"limit_id": "codex", "primary": map[string]any{"used_percent": 17.0, "window_minutes": 10080, "resets_at": 1893456000}, "secondary": nil, "plan_type": "plus", "credits": map[string]any{"has_credits": false, "unlimited": false, "balance": "0"}}})
}

func turn(ts, model, cwd string) string {
	return line(ts, "turn_context", map[string]any{"turn_id": "t1", "model": model, "cwd": cwd})
}

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sumTokens(evs []core.UsageEvent) core.Tokens {
	var t core.Tokens
	for _, e := range evs {
		t.Add(e.Tokens)
	}
	return t
}

// dedupe mimics the runtime: one event per non-empty DedupeKey.
func dedupe(evs []core.UsageEvent) []core.UsageEvent {
	seen := map[string]bool{}
	var out []core.UsageEvent
	for _, e := range evs {
		if e.DedupeKey != "" {
			if seen[e.DedupeKey] {
				continue
			}
			seen[e.DedupeKey] = true
		}
		out = append(out, e)
	}
	return out
}

func TestLegacyDeltas(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		meta("s1", "", "/Users/x/code/MyProj"),
		turn("2026-10-20T10:00:01Z", "gpt-5-codex", "/Users/x/code/MyProj"),
		tc("2026-10-20T10:00:02Z", u(1000, 200, 50, 10), u(1000, 200, 50, 10)),
		tc("2026-10-20T10:00:03Z", u(1000, 200, 50, 10), u(1000, 200, 50, 10)), // repeated snapshot
		tc("2026-10-20T10:00:04Z", u(2500, 1100, 80, 10), u(1500, 900, 30, 0)),
		`{"timestamp":"2026-10-20T10:00:05Z","type":"response_item","payload":{"type":"message","content":"mentions \"token_count\" in text"}}`,
		tc("2026-10-20T11:30:00Z", u(4000, 2000, 100, 20), u(1500, 900, 20, 10)),
	}, "\n"))
	evs, err := parseRollout(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 3 {
		t.Fatalf("want 3 events, got %d", len(evs))
	}
	got := sumTokens(evs)
	// raw totals: input 4000 (cached 2000), output 100 (reasoning 20)
	want := core.Tokens{Input: 2000, CacheRead: 2000, Output: 80, Reasoning: 20}
	if got != want {
		t.Fatalf("tokens = %+v, want %+v", got, want)
	}
	e := evs[0]
	if e.Model != "gpt-5-codex" || e.Project != "MyProj" || e.Requests != 1 || e.Source != core.SourceLocalLog {
		t.Fatalf("bad event fields: %+v", e)
	}
	if e.AccountKey != core.AccountKey("acct-1") {
		t.Fatalf("account key not from creator_account_id")
	}
	if e.Tokens.Output+e.Tokens.Reasoning != 50 {
		t.Fatalf("reasoning double counted: %+v", e.Tokens)
	}
}

func TestStaleRegressionAndReset(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		meta("s1", "", "/p/A"),
		tc("2026-10-20T10:00:02Z", u(100000, 0, 1000, 0), u(100000, 0, 1000, 0)),
		tc("2026-10-20T10:00:03Z", u(99000, 0, 990, 0), u(500, 0, 10, 0)), // stale replay → skip
		tc("2026-10-20T10:00:04Z", u(101000, 0, 1010, 0), u(1000, 0, 10, 0)),
		tc("2026-10-20T10:00:05Z", u(300, 0, 5, 0), u(300, 0, 5, 0)), // genuine reset → count last
	}, "\n"))
	evs, _ := parseRollout(r)
	got := sumTokens(evs)
	if got.Input != 100000+1000+300 || got.Output != 1000+10+5 {
		t.Fatalf("unexpected totals %+v", got)
	}
}

func TestForkCopiedPrefixDeduped(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, ".codex")
	parent := []string{
		meta("P", "", "/p/Proj"),
		turn("2026-10-20T10:00:01Z", "gpt-5", "/p/Proj"),
		tc("2026-10-20T10:00:02Z", u(1000, 0, 10, 0), u(1000, 0, 10, 0)),
		tc("2026-10-20T10:01:00Z", u(3000, 500, 30, 0), u(2000, 500, 20, 0)),
	}
	write(t, filepath.Join(home, "sessions/2026/10/20/rollout-2026-10-20T10-00-00-P.jsonl"), parent...)
	// Child: leaf meta (forked from P) + embedded parent meta, copied rows with rewritten
	// timestamps, then its own work continuing the cumulative counter.
	write(t, filepath.Join(home, "sessions/2026/10/21/rollout-2026-10-21T09-00-00-C.jsonl"),
		meta("C", "P", "/p/Proj"),
		meta("P", "", "/p/Proj"),
		turn("2026-10-21T09:00:00Z", "gpt-5", "/p/Proj"),
		tc("2026-10-21T09:00:00.100Z", u(1000, 0, 10, 0), u(1000, 0, 10, 0)),
		tc("2026-10-21T09:00:00.200Z", u(3000, 500, 30, 0), u(2000, 500, 20, 0)),
		tc("2026-10-21T09:05:00Z", u(7000, 3000, 70, 0), u(4000, 2500, 40, 0)),
	)
	// Grandchild without embedded metas: only knows its direct parent C.
	write(t, filepath.Join(home, "archived_sessions/rollout-2026-10-22T09-00-00-G.jsonl"),
		meta("G", "C", "/p/Proj"),
		tc("2026-10-22T09:00:00.100Z", u(1000, 0, 10, 0), u(1000, 0, 10, 0)),
		tc("2026-10-22T09:00:00.200Z", u(3000, 500, 30, 0), u(2000, 500, 20, 0)),
		tc("2026-10-22T09:00:00.300Z", u(7000, 3000, 70, 0), u(4000, 2500, 40, 0)),
		tc("2026-10-22T09:10:00Z", u(8000, 3000, 80, 0), u(1000, 0, 10, 0)),
	)
	env := &core.Env{Home: dir, Cache: &memCache{}, Now: time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC),
		Options: map[string]string{"usage_api": "false"}}
	p := &Provider{}
	if !p.Detect(env) {
		t.Fatal("detect false")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	evs := dedupe(res.Events)
	got := sumTokens(evs)
	// True usage = final cumulative counter of the family: input 8000 (cached 3000), output 80.
	if got.Input+got.CacheRead != 8000 || got.CacheRead != 3000 || got.Output != 80 {
		t.Fatalf("fork family overcounted/undercounted: %+v (events %d of %d)", got, len(evs), len(res.Events))
	}
	if len(res.Limits) != 1 || res.Limits[0].Window != "weekly" || *res.Limits[0].UsedPercent != 17 {
		t.Fatalf("limits from logs: %+v", res.Limits)
	}
}

func TestLedgerAuthoritative(t *testing.T) {
	ledger := func(ts, thread, resp string, usage map[string]any) string {
		return line(ts, "token_usage_record", map[string]any{"thread_id": thread, "turn_id": "t1", "response_id": resp, "usage": usage})
	}
	r := strings.NewReader(strings.Join([]string{
		meta("L", "", "/p/Led"),
		turn("2026-10-20T10:00:00Z", "gpt-6.1-sol", "/p/Led"),
		// copied ancestor ledger row (other thread) → not owned
		ledger("2026-10-20T10:00:00.5Z", "ANCESTOR", "resp_0", u(999, 0, 9, 0)),
		ledger("2026-10-20T10:00:01Z", "L", "resp_1", u(1000, 400, 10, 2)),
		tc("2026-10-20T10:00:01.1Z", u(1000, 400, 10, 2), u(1000, 400, 10, 2)), // mirror
		ledger("2026-10-20T10:00:02Z", "L", "resp_2", u(2000, 1000, 20, 0)),
		ledger("2026-10-20T10:00:02Z", "L", "resp_2", u(2000, 1000, 20, 0)), // replay (deduped by key)
		tc("2026-10-20T10:00:02.1Z", u(3000, 1400, 30, 2), u(2000, 1000, 20, 0)),
	}, "\n"))
	evs, err := parseRollout(r)
	if err != nil {
		t.Fatal(err)
	}
	evs = dedupe(evs)
	got := sumTokens(evs)
	want := core.Tokens{Input: 1600, CacheRead: 1400, Output: 28, Reasoning: 2}
	if got != want || len(evs) != 2 {
		t.Fatalf("ledger tokens %+v (n=%d), want %+v", got, len(evs), want)
	}
	if evs[0].Model != "gpt-6.1-sol" || !strings.HasPrefix(evs[0].DedupeKey, keyLedger) {
		t.Fatalf("bad ledger event %+v", evs[0])
	}
}

func TestLedgerAfterMirror(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		meta("L", "", "/p/Led"),
		tc("2026-10-20T10:00:01Z", u(1000, 0, 10, 0), u(1000, 0, 10, 0)),
		line("2026-10-20T10:00:01.2Z", "token_usage_record", map[string]any{"thread_id": "L", "response_id": "r1", "usage": u(1000, 0, 10, 0)}),
	}, "\n"))
	evs, _ := parseRollout(r)
	if got := sumTokens(evs); got.Input != 1000 || len(evs) != 1 {
		t.Fatalf("mirror before ledger double counted: %+v n=%d", got, len(evs))
	}
}

func TestSubagentInheritedOrdinals(t *testing.T) {
	m := line("2026-10-20T10:00:00Z", "session_meta", map[string]any{"id": "S", "subagent_history_start_ordinal": 10})
	withOrd := func(ord int, s string) string {
		var v map[string]any
		_ = json.Unmarshal([]byte(s), &v)
		v["ordinal"] = ord
		b, _ := json.Marshal(v)
		return string(b)
	}
	r := strings.NewReader(strings.Join([]string{
		m,
		withOrd(3, tc("2026-10-20T10:00:01Z", u(5000, 0, 50, 0), u(5000, 0, 50, 0))),
		withOrd(12, tc("2026-10-20T10:00:02Z", u(5600, 0, 60, 0), u(600, 0, 10, 0))),
	}, "\n"))
	evs, _ := parseRollout(r)
	if got := sumTokens(evs); got.Input != 600 || got.Output != 10 {
		t.Fatalf("subagent inherited prefix counted: %+v", got)
	}
}

func jwt(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func TestAuthAndWham(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, ".codex")
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	idt := jwt(map[string]any{"email": "me@example.com", "exp": now.Add(-time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro", "chatgpt_account_id": "acct-9"}})
	at := jwt(map[string]any{"exp": now.Add(time.Hour).Unix()})
	authJSON, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil,
		"tokens": map[string]any{"id_token": idt, "access_token": at, "refresh_token": "never-used", "account_id": "acct-9"}})
	write(t, filepath.Join(home, "auth.json"), string(authJSON))

	var gotAuth, gotAcct string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAcct = r.Header.Get("Authorization"), r.Header.Get("ChatGPT-Account-Id")
		if r.URL.Path != "/backend-api/wham/usage" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":42,"reset_at":%d,"limit_window_seconds":18000},
			"secondary_window":{"used_percent":7,"reset_at":%d,"limit_window_seconds":604800}},
			"credits":{"has_credits":true,"unlimited":false,"balance":"12.5"},
			"additional_rate_limits":[{"limit_name":"GPT-5.3-Codex-Spark","metered_feature":"codex_spark","rate_limit":{"primary_window":{"used_percent":3,"reset_at":%d,"limit_window_seconds":18000}}}]}`,
			now.Add(2*time.Hour).Unix(), now.Add(72*time.Hour).Unix(), now.Add(time.Hour).Unix())
	}))
	defer srv.Close()
	write(t, filepath.Join(home, "config.toml"), `# chatgpt_base_url = "https://ignored"`, `chatgpt_base_url = "`+srv.URL+`/backend-api/"`, `model = "x"`)

	env := &core.Env{Home: dir, Cache: &memCache{}, Now: now, HTTP: srv.Client()}
	res, err := (&Provider{}).Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer "+at || gotAcct != "acct-9" {
		t.Fatalf("headers not sent correctly")
	}
	if len(res.Accounts) != 1 {
		t.Fatalf("accounts: %+v", res.Accounts)
	}
	a := res.Accounts[0]
	if a.Label != "me@example.com" || a.PlanName != "Pro" || a.BillingMode != core.BillingSubscription || *a.PlanMonthlyUSD != 200 || a.AccountKey != core.AccountKey("acct-9") {
		t.Fatalf("account: %+v", a)
	}
	byWin := map[string]core.Limit{}
	for _, l := range res.Limits {
		byWin[l.Window] = l
	}
	if l := byWin["session"]; l.UsedPercent == nil || *l.UsedPercent != 42 || !l.ResetsAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("session limit: %+v", l)
	}
	if l := byWin["weekly"]; l.UsedPercent == nil || *l.UsedPercent != 7 {
		t.Fatalf("weekly limit: %+v", l)
	}
	if l := byWin["codex_spark_session"]; l.UsedPercent == nil || *l.UsedPercent != 3 {
		t.Fatalf("spark limit missing: %+v", res.Limits)
	}
	if l := byWin["credits"]; l.Limit == nil || *l.Limit != 12.5 {
		t.Fatalf("credits: %+v", l)
	}
}

func TestAPIKeyModeAndExpiredToken(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-test"}`)
	a, err := readAuth(dir, time.Now())
	if err != nil || !a.APIKeyMode || a.account("").BillingMode != core.BillingAPI {
		t.Fatalf("api key mode: %+v %v", a, err)
	}
	now := time.Now()
	authJSON, _ := json.Marshal(map[string]any{"tokens": map[string]any{"access_token": jwt(map[string]any{"exp": now.Add(-time.Minute).Unix()})}})
	write(t, filepath.Join(dir, "auth.json"), string(authJSON))
	a, _ = readAuth(dir, now)
	if a.AccessToken != "" {
		t.Fatal("expired access token must not be used (never refresh)")
	}
}

func TestLogResetsInSecondsAndRollover(t *testing.T) {
	ev := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	w := (&logWindow{UsedPercent: ptr(50), WindowMinutes: ptr(300), ResetsInSeconds: ptr(3600)}).toWindow(ev)
	if !w.ResetsAt.Equal(ev.Add(time.Hour)) {
		t.Fatalf("resets_in_seconds not relative to event: %v", w.ResetsAt)
	}
	s := &rateSnapshot{Sets: []limitSet{{ID: "codex", Primary: w}}}
	ls := s.limits("k", ev.Add(2*time.Hour))
	if *ls[0].UsedPercent != 0 || ls[0].ResetsAt != nil || ls[0].Window != "session" {
		t.Fatalf("rolled-over window should read 0%%: %+v", ls[0])
	}
}

func ptr(f float64) *float64 { return &f }
