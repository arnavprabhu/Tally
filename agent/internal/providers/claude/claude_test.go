package claude

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

type memCache struct {
	mu    sync.Mutex
	calls map[string]int
	data  map[string][]core.UsageEvent
}

func (m *memCache) Events(path string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls == nil {
		m.calls, m.data = map[string]int{}, map[string][]core.UsageEvent{}
	}
	if ev, ok := m.data[path]; ok {
		return ev, nil
	}
	m.calls[path]++
	ev, err := parse()
	if err == nil {
		m.data[path] = ev
	}
	return ev, err
}

func testHome(t *testing.T) string {
	t.Helper()
	h, err := filepath.Abs("testdata/home")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func noEnv(t *testing.T) {
	t.Helper()
	old := getenv
	getenv = func(string) string { return "" }
	t.Cleanup(func() { getenv = old })
}

func fakePrice(t *testing.T) {
	t.Helper()
	old := priceFn
	// $1/M input, $10/M output, $0.1/M cache read, $1.25/M cache write (5m).
	priceFn = func(_, _ string, _ time.Time, tk core.Tokens) float64 {
		return (float64(tk.Input)*1 + float64(tk.Output)*10 + float64(tk.CacheRead)*0.1 + float64(tk.CacheWrite)*1.25) / 1e6
	}
	t.Cleanup(func() { priceFn = old })
}

func TestParseFile(t *testing.T) {
	noEnv(t)
	fakePrice(t)
	home := testHome(t)
	known := map[string]string{}
	evs, err := parseFile(filepath.Join(home, ".claude/projects/-Users-test-code-myapp/sess1.jsonl"), known)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]core.UsageEvent{}
	for _, e := range evs {
		byKey[e.DedupeKey] = e
	}
	if len(evs) != 4 {
		t.Fatalf("want 4 events (msg_1 final, msg_2, msg_4, old), got %d: %+v", len(evs), evs)
	}
	e1 := byKey["msg_1:req_1"]
	if e1.Tokens != (core.Tokens{Input: 10, Output: 50, CacheWrite: 100, CacheRead: 1000}) {
		t.Errorf("msg_1 should keep final chunk, got %+v", e1.Tokens)
	}
	if e1.Model != "claude-sonnet-4-5" || e1.Project != "myapp" || e1.Source != core.SourceLocalLog || e1.Requests != 1 || e1.Provider != "claude" {
		t.Errorf("msg_1 fields wrong: %+v", e1)
	}
	if !e1.Time.Equal(time.Date(2026, 10, 20, 10, 0, 2, 0, time.UTC)) {
		t.Errorf("msg_1 time: %v", e1.Time)
	}
	e2 := byKey["msg_2:req_2"]
	// base: 3*1 + 7*10 + 2000*1.25 = 2573 µ$; 1h premium: 500 * 1 * 0.75 = 375 µ$
	if want := 2948.0 / 1e6; math.Abs(e2.CostUSD-want) > 1e-12 {
		t.Errorf("msg_2 cost = %v want %v", e2.CostUSD, want)
	}
	if _, ok := byKey["session:s1:msg_4"]; !ok {
		t.Errorf("msg_4 without requestId should use session key; keys=%v", keys(byKey))
	}
	for k := range byKey {
		if strings.Contains(k, "msg_s") || strings.Contains(k, "msg_z") || strings.Contains(k, "msg_3") {
			t.Errorf("synthetic/zero/incomplete row leaked: %s", k)
		}
	}
	if byKey["msg_old:req_old"].Model != "claude-3-5-sonnet" {
		t.Errorf("old model normalize: %q", byKey["msg_old:req_old"].Model)
	}
}

func keys(m map[string]core.UsageEvent) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestIncompleteReplacedByComplete(t *testing.T) {
	in := `{"type":"assistant","requestId":"r","timestamp":"2026-10-20T10:00:00Z","message":{"id":"m","model":"claude-x","stop_reason":null,"usage":{"input_tokens":400,"output_tokens":0}}}
{"type":"assistant","requestId":"r","timestamp":"2026-10-20T10:00:01Z","message":{"id":"m","model":"claude-x","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":9,"cache_read_input_tokens":100}}}
{"type":"assistant","requestId":"r","timestamp":"2026-10-20T10:00:02Z","message":{"id":"m","model":"claude-x","stop_reason":null,"usage":{"input_tokens":400,"output_tokens":0}}}`
	evs, err := parseReader(strings.NewReader(in), "-tmp-proj", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Tokens.Output != 9 || evs[0].Tokens.CacheRead != 100 {
		t.Fatalf("complete row should win: %+v", evs)
	}
	if evs[0].Project != "proj" {
		t.Errorf("dir-decoded project: %q", evs[0].Project)
	}
}

func TestCollect(t *testing.T) {
	noEnv(t)
	home := testHome(t)
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("Authorization") != "Bearer sk-ant-oat01-FAKE-TEST-TOKEN" || r.Header.Get("anthropic-beta") != "oauth-2025-04-20" {
			w.WriteHeader(401)
			return
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "claude-code/2.0.99") {
			t.Errorf("user agent: %q", r.Header.Get("User-Agent"))
		}
		data, _ := os.ReadFile("testdata/usage.json")
		w.Write(data)
	}))
	defer srv.Close()
	oldURL := usageURL
	usageURL = srv.URL
	defer func() { usageURL = oldURL }()

	cache := &memCache{}
	env := &core.Env{
		Home: home, OS: "linux", HTTP: srv.Client(), Cache: cache,
		Now: time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC), Since: time.Date(2026, 7, 28, 0, 0, 0, 0, time.UTC),
		Options: map[string]string{}, Logf: func(f string, a ...any) { t.Logf(f, a...) },
	}
	p := provider{}
	if !p.Detect(env) {
		t.Fatal("detect false")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Accounts) != 1 {
		t.Fatalf("accounts: %+v", res.Accounts)
	}
	a := res.Accounts[0]
	if a.AccountKey != core.AccountKey("test.user@example.com") || a.Label != "test.user@example.com" ||
		a.PlanName != "Max 20x" || a.BillingMode != core.BillingSubscription || a.PlanMonthlyUSD == nil || *a.PlanMonthlyUSD != 200 {
		t.Errorf("account: %+v", a)
	}
	// sess1: msg_1, msg_2, msg_4 (old one filtered by Since); sess2: msg_9, msg_2 (sidechain dup, same key).
	if len(res.Events) != 5 {
		t.Fatalf("events: %d %+v", len(res.Events), res.Events)
	}
	projects := map[string]int{}
	for _, e := range res.Events {
		if e.AccountKey != a.AccountKey {
			t.Errorf("event account key not set")
		}
		projects[e.Project]++
		if e.DedupeKey == "msg_9:req_9" && e.Model != "claude-haiku-4-5" {
			t.Errorf("bedrock model normalize: %q", e.Model)
		}
	}
	if projects["myapp"] != 3 || projects["other-app"] != 2 {
		t.Errorf("projects: %v", projects)
	}

	// Limits.
	got := map[string]core.Limit{}
	for _, l := range res.Limits {
		got[l.Window] = l
	}
	if hits != 1 {
		t.Errorf("usage endpoint hits = %d", hits)
	}
	s := got["session"]
	if s.UsedPercent == nil || *s.UsedPercent != 42.5 || s.ResetsAt == nil || s.ResetsAt.Hour() != 18 || s.Unit != "percent" {
		t.Errorf("session: %+v", s)
	}
	if _, ok := got["weekly_opus"]; ok {
		t.Error("null utilization should be skipped")
	}
	for _, w := range []string{"weekly", "weekly_sonnet", "routines", "weekly_fable", "extra_usage"} {
		if _, ok := got[w]; !ok {
			t.Errorf("missing window %s (got %v)", w, got)
		}
	}
	if _, ok := got["weekly_all-models"]; ok {
		t.Error("all-models scope should be dropped")
	}
	if _, ok := got["weekly_x"]; ok {
		t.Error("boolean percent should be ignored")
	}
	ex := got["extra_usage"]
	if *ex.Used != 12.5 || *ex.Limit != 50 || *ex.UsedPercent != 25 || ex.Unit != "usd" {
		t.Errorf("extra usage: %+v", ex)
	}

	// Second run: cache hit, no re-parse.
	if _, err := p.Collect(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	for path, n := range cache.calls {
		if n != 1 {
			t.Errorf("%s parsed %d times", filepath.Base(path), n)
		}
	}
}

func TestLimits429AndExpiry(t *testing.T) {
	noEnv(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	oldURL := usageURL
	usageURL = srv.URL
	defer func() {
		usageURL = oldURL
		rlMu.Lock()
		blockedUntil = time.Time{}
		rlMu.Unlock()
	}()
	now := time.Now()
	env := &core.Env{HTTP: srv.Client(), Now: now}
	creds := &oauthCreds{AccessToken: "x", ExpiresAt: now.Add(time.Hour)}
	if _, err := fetchLimits(context.Background(), env, creds, "", "2.1.0"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("want 429 error, got %v", err)
	}
	if _, err := fetchLimits(context.Background(), env, creds, "", "2.1.0"); err == nil || hits != 1 {
		t.Fatalf("second call should be blocked locally; hits=%d err=%v", hits, err)
	}
	rlMu.Lock()
	blockedUntil = time.Time{}
	rlMu.Unlock()
	expired := &oauthCreds{AccessToken: "x", ExpiresAt: now.Add(-time.Minute)}
	if _, err := fetchLimits(context.Background(), env, expired, "", "2.1.0"); err == nil || hits != 1 {
		t.Fatalf("expired token must not call the API; hits=%d err=%v", hits, err)
	}
	noScope := &oauthCreds{AccessToken: "x", Scopes: []string{"user:inference"}}
	if _, err := fetchLimits(context.Background(), env, noScope, "", "2.1.0"); err == nil || hits != 1 {
		t.Fatalf("token without user:profile must not call the API; hits=%d", hits)
	}
}

func TestKeychainGating(t *testing.T) {
	noEnv(t)
	called := 0
	old := keychainRead
	keychainRead = func(context.Context) ([]byte, error) {
		called++
		return []byte(`{"claudeAiOauth":{"accessToken":"kc","subscriptionType":"pro"}}`), nil
	}
	defer func() { keychainRead = old }()
	empty := t.TempDir()

	env := &core.Env{Home: empty, OS: "darwin", Options: map[string]string{}}
	if c, _, _ := loadCreds(context.Background(), env); c != nil || called != 0 {
		t.Fatal("daemon mode must not read the keychain")
	}
	// Merely enabling the provider (runtime.ExplicitOption) is not Keychain consent,
	// nor is any value other than the documented keychain=1.
	for k, v := range map[string]string{"tally.explicitly_enabled": "true", "keychain": "on"} {
		env.Options = map[string]string{k: v}
		if c, _, _ := loadCreds(context.Background(), env); c != nil || called != 0 {
			t.Fatalf("daemon with %s=%s must not read the keychain", k, v)
		}
	}
	env.Options = map[string]string{"keychain": "1"}
	if c, src, _ := loadCreds(context.Background(), env); c == nil || src != "keychain" || called != 1 {
		t.Fatal("keychain=1 should allow the keychain read")
	}
	env = &core.Env{Home: empty, OS: "darwin", Interactive: true}
	if c, _, _ := loadCreds(context.Background(), env); c == nil || c.SubscriptionType != "pro" || called != 2 {
		t.Fatal("interactive should allow the keychain read")
	}
	env = &core.Env{Home: empty, OS: "linux", Interactive: true}
	if c, _, _ := loadCreds(context.Background(), env); c != nil || called != 2 {
		t.Fatal("no keychain on linux")
	}
}

func TestInferPlan(t *testing.T) {
	cases := []struct {
		sub, org, tier string
		name           string
		price          float64 // -1 = nil
	}{
		{"max", "", "default_claude_max_20x", "Max 20x", 200},
		{"", "claude_max", "default_claude_max_5x", "Max 5x", 100},
		{"pro", "", "", "Pro", 20},
		{"", "claude_pro", "", "Pro", 20},
		{"", "", "default_claude_max_5x", "Max 5x", 100},
		{"", "claude_team", "", "Team", -1},
		{"", "claude_enterprise", "", "Enterprise", -1},
		{"max", "", "", "Max", -1},
	}
	for _, c := range cases {
		p, ok := inferPlan(c.sub, c.org, c.tier)
		if !ok || p.Name != c.name || (c.price < 0) != (p.Price == nil) || (p.Price != nil && *p.Price != c.price) {
			t.Errorf("%+v → %+v ok=%v", c, p, ok)
		}
	}
	if _, ok := inferPlan("", "", ""); ok {
		t.Error("empty should be unknown")
	}
}

func TestAPIKeyAccount(t *testing.T) {
	old := getenv
	getenv = func(k string) string {
		if k == "ANTHROPIC_API_KEY" {
			return "sk-ant-api03-fake"
		}
		return ""
	}
	defer func() { getenv = old }()
	a, ok := buildAccount(&claudeConfig{}, nil)
	if !ok || a.BillingMode != core.BillingAPI || a.AccountKey != "" {
		t.Errorf("api account: %+v %v", a, ok)
	}
}

func TestNormalizeModel(t *testing.T) {
	for in, want := range map[string]string{
		"claude-sonnet-4-5-20250929":                      "claude-sonnet-4-5",
		"anthropic.claude-opus-4-1-20250805-v1:0":         "claude-opus-4-1",
		"us.anthropic.claude-sonnet-4-20250514-v1:0":      "claude-sonnet-4",
		"claude-opus-4-5@20251101":                        "claude-opus-4-5",
		"claude-haiku-4-5":                                "claude-haiku-4-5",
		"local/Some-Model-20250101":                       "local/Some-Model-20250101",
		"global.anthropic.claude-haiku-4-5-20251001-v1:0": "claude-haiku-4-5",
	} {
		if got := NormalizeModel(in); got != want {
			t.Errorf("NormalizeModel(%q) = %q want %q", in, got, want)
		}
	}
}

func TestProjectHelpers(t *testing.T) {
	if got := encodeProjectPath("/Users/a/my.app"); got != "-Users-a-my-app" {
		t.Errorf("encode: %s", got)
	}
	if got := projectDirName("/h/.claude/projects/-Users-a-x/sess/subagents/a.jsonl"); got != "-Users-a-x" {
		t.Errorf("projectDirName: %s", got)
	}
	if got := decodeProjectDir("-Users-a-my-app", map[string]string{"-Users-a-my-app": "my-app"}); got != "my-app" {
		t.Errorf("decode known: %s", got)
	}
	if got := extractCwd([]byte(`{"a":1,"cwd":"/x/y \"q\"","b":2}`)); got != `/x/y "q"` {
		t.Errorf("extractCwd: %q", got)
	}
}

func TestRootsIncludeConfigDirAndDesktop(t *testing.T) {
	home := t.TempDir()
	cfg := t.TempDir()
	must := func(p string) {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must(filepath.Join(home, ".claude", "projects"))
	must(filepath.Join(cfg, "projects"))
	desk := filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions", "a", "b")
	must(filepath.Join(desk, ".claude", "projects"))
	if err := os.WriteFile(filepath.Join(desk, "audit.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(filepath.Join(home, ".claude-swap-backup", "sessions", "2-work", "projects"))
	old := getenv
	getenv = func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return cfg
		}
		return ""
	}
	defer func() { getenv = old }()
	roots := projectRoots(home, "darwin", nil)
	if len(roots) != 5 {
		t.Fatalf("roots: %d %v", len(roots), roots)
	}
}
