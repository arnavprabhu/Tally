package hermes

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// schema is the subset of Hermes' state.db (schema v20+) the provider reads.
const schema = `
CREATE TABLE sessions (id TEXT PRIMARY KEY, source TEXT NOT NULL, model TEXT, started_at REAL NOT NULL,
  input_tokens INTEGER DEFAULT 0, output_tokens INTEGER DEFAULT 0, cache_read_tokens INTEGER DEFAULT 0,
  cache_write_tokens INTEGER DEFAULT 0, reasoning_tokens INTEGER DEFAULT 0, cwd TEXT, git_repo_root TEXT,
  billing_provider TEXT, billing_base_url TEXT, billing_mode TEXT, estimated_cost_usd REAL, actual_cost_usd REAL,
  cost_status TEXT, api_call_count INTEGER DEFAULT 0, content_secret TEXT);
CREATE TABLE messages (id INTEGER PRIMARY KEY, session_id TEXT, role TEXT, content TEXT, timestamp REAL);
CREATE TABLE session_model_usage (session_id TEXT NOT NULL, model TEXT NOT NULL,
  billing_provider TEXT NOT NULL DEFAULT '', billing_base_url TEXT NOT NULL DEFAULT '',
  billing_mode TEXT NOT NULL DEFAULT '', task TEXT NOT NULL DEFAULT '', api_call_count INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0, cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens INTEGER NOT NULL DEFAULT 0, estimated_cost_usd REAL NOT NULL DEFAULT 0,
  actual_cost_usd REAL NOT NULL DEFAULT 0, cost_status TEXT, cost_source TEXT, first_seen REAL, last_seen REAL,
  PRIMARY KEY (session_id, model, billing_provider, billing_base_url, billing_mode, task));`

var t0 = time.Date(2026, 10, 20, 14, 30, 0, 0, time.UTC)

func ts(d time.Duration) float64 { return float64(t0.Add(d).Unix()) }

func makeDB(t *testing.T, home string, stmts ...string) {
	t.Helper()
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(home, "state.db")}).EscapedPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range append([]string{schema}, stmts...) {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v: %s", err, s)
		}
	}
}

func isolate(t *testing.T) {
	for _, k := range []string{"HERMES_HOME", "HERMES_DATA_DIR_SUFFIX", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, "")
	}
}

func testEnv(home string) *core.Env {
	return &core.Env{Home: home, Now: t0.Add(48 * time.Hour), Since: t0.Add(-24 * time.Hour), Options: map[string]string{}, Logf: func(string, ...any) {}}
}

func byKey(evs []core.UsageEvent) map[string]core.UsageEvent {
	m := map[string]core.UsageEvent{}
	for _, e := range evs {
		m[e.DedupeKey] = e
	}
	return m
}

func TestCollectUsageRows(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	h := filepath.Join(home, ".hermes")
	makeDB(t, h,
		`INSERT INTO sessions VALUES ('s1','cli','claude-sonnet-4-5',`+f(ts(0))+`,1000,500,9000,100,0,'/Users/x/code/Tally/agent','/Users/x/code/Tally','anthropic','https://api.anthropic.com',NULL,0.5,NULL,'estimated',3,'SECRET PROMPT')`,
		// main loop on anthropic, then a /model switch to codex, plus an aux vision call
		`INSERT INTO session_model_usage VALUES ('s1','claude-sonnet-4-5','anthropic','https://api.anthropic.com','','',2,800,400,9000,100,0,0.42,0,'estimated','official_docs_snapshot',`+f(ts(0))+`,`+f(ts(3*time.Hour))+`)`,
		`INSERT INTO session_model_usage VALUES ('s1','gpt-5.5','openai-codex','https://chatgpt.com/backend-api/codex','subscription_included','',1,200,100,0,0,40,0,0,'included','none',`+f(ts(time.Hour))+`,`+f(ts(time.Hour))+`)`,
		`INSERT INTO session_model_usage VALUES ('s1','google/gemini-3-flash','openrouter','https://openrouter.ai/api/v1','','vision',1,50,10,0,0,0,0.001,0.002,NULL,NULL,`+f(ts(2*time.Hour))+`,`+f(ts(2*time.Hour))+`)`,
		// legacy session without per-route rows → residual from the aggregate
		`INSERT INTO sessions VALUES ('s2','telegram','qwen3-coder',`+f(ts(5*time.Hour))+`,300,30,0,0,0,'/srv/bot',NULL,'custom','http://127.0.0.1:8000/v1',NULL,NULL,NULL,NULL,2,NULL)`,
		// out of window (older than now-90d) → ignored
		`INSERT INTO sessions VALUES ('old','cli','m',`+f(ts(-100*24*time.Hour))+`,1,1,0,0,0,NULL,NULL,'anthropic','',NULL,NULL,NULL,NULL,1,NULL)`,
		`INSERT INTO session_model_usage VALUES ('old','m','anthropic','','','',1,1,1,0,0,0,0,0,NULL,NULL,`+f(ts(-100*24*time.Hour))+`,`+f(ts(-100*24*time.Hour))+`)`,
	)
	env := testEnv(home)
	p := provider{}
	if !p.Detect(env) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 4 {
		t.Fatalf("events = %d: %+v", len(res.Events), res.Events)
	}
	ev := byKey(res.Events)
	a := ev["hermes:s1\x1fclaude-sonnet-4-5\x1fanthropic\x1fhttps://api.anthropic.com\x1f\x1f"]
	if a.Tokens != (core.Tokens{Input: 800, Output: 400, CacheRead: 9000, CacheWrite: 100}) || a.Requests != 2 ||
		a.CostUSD != 0.42 || a.Project != "Tally" || !a.Time.Equal(t0) || a.Provider != id || a.Source != core.SourceLocalLog {
		t.Fatalf("anthropic row = %+v", a)
	}
	c := ev["hermes:s1\x1fgpt-5.5\x1fopenai-codex\x1fhttps://chatgpt.com/backend-api/codex\x1fsubscription_included\x1f"]
	if c.Tokens.Output != 60 || c.Tokens.Reasoning != 40 || !c.Time.Equal(t0.Add(time.Hour)) {
		t.Fatalf("codex row = %+v", c) // reasoning is split out of output, not added
	}
	v := ev["hermes:s1\x1fgoogle/gemini-3-flash\x1fopenrouter\x1fhttps://openrouter.ai/api/v1\x1f\x1fvision"]
	if v.CostUSD != 0.002 { // actual billed cost preferred over the estimate
		t.Fatalf("aux row = %+v", v)
	}
	r := ev["hermes:s2:residual"]
	if r.Tokens != (core.Tokens{Input: 300, Output: 30}) || r.Model != "qwen3-coder" || r.Project != "bot" || r.Requests != 2 {
		t.Fatalf("residual = %+v", r)
	}
	// s1's counters are covered by its per-route rows (residual = max(0, session - sum(rows)), as /insights).
	if _, ok := ev["hermes:s1:residual"]; ok {
		t.Fatal("unexpected s1 residual")
	}

	accts := map[string]core.Account{}
	for _, ac := range res.Accounts {
		accts[ac.Label] = ac
	}
	want := map[string]string{
		"Hermes Agent · Anthropic API":   core.BillingAPI,
		"Hermes Agent · ChatGPT (Codex)": core.BillingSubscription,
		"Hermes Agent · OpenRouter":      core.BillingAPI,
		"Hermes Agent · Local models":    core.BillingFree,
	}
	if len(accts) != len(want) {
		t.Fatalf("accounts = %+v", res.Accounts)
	}
	for label, billing := range want {
		ac, ok := accts[label]
		if !ok || ac.BillingMode != billing || ac.Provider != id || ac.AccountKey == "" {
			t.Fatalf("account %q = %+v", label, ac)
		}
	}
	if a.AccountKey != accts["Hermes Agent · Anthropic API"].AccountKey || r.AccountKey != accts["Hermes Agent · Local models"].AccountKey {
		t.Fatal("event account keys must match their route accounts")
	}
}

func f(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func TestProfilesHermesHomeAndDedupe(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	row := `INSERT INTO session_model_usage VALUES ('sx','glm-5','nous','https://inference-api.nousresearch.com/v1','','',%d,%d,10,0,0,0,0,0,NULL,NULL,` + f(ts(0)) + `,` + f(ts(0)) + `)`
	sess := `INSERT INTO sessions VALUES ('sx','cli','glm-5',` + f(ts(0)) + `,0,0,0,0,0,NULL,NULL,'nous','',NULL,NULL,NULL,NULL,0,NULL)`
	makeDB(t, filepath.Join(home, ".hermes"), sess, fmt.Sprintf(row, 1, 100))
	// the same session moved into a profile with more usage → one event, larger copy wins at runtime
	makeDB(t, filepath.Join(home, ".hermes", "profiles", "work"), sess, fmt.Sprintf(row, 2, 150))
	custom := filepath.Join(home, "elsewhere", "hermes")
	makeDB(t, custom, `INSERT INTO sessions VALUES ('sy','cli','m',`+f(ts(0))+`,5,5,0,0,0,NULL,NULL,'openrouter','',NULL,NULL,NULL,NULL,1,NULL)`)
	t.Setenv("HERMES_HOME", custom)
	env := testEnv(home)
	if got := len(homes(env)); got != 3 {
		t.Fatalf("homes = %d", got)
	}
	res, err := provider{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]int{}
	for _, e := range res.Events {
		keys[e.DedupeKey]++
	}
	if len(keys) != 2 || keys["hermes:sx\x1fglm-5\x1fnous\x1fhttps://inference-api.nousresearch.com/v1\x1f\x1f"] != 2 {
		t.Fatalf("keys = %v", keys)
	}
	var nous *core.Account
	for i := range res.Accounts {
		if res.Accounts[i].Label == "Hermes Agent · Nous Portal" {
			nous = &res.Accounts[i]
		}
	}
	if nous == nil || nous.BillingMode != core.BillingSubscription {
		t.Fatalf("nous route account = %+v", res.Accounts)
	}
}

// TestChatGPTSubscriptionUsage reproduces Hermes driving a ChatGPT (Codex OAuth) login over
// HTTP, as recorded on a real store: main-loop rows with billing_mode=subscription_included
// and $0 recorded cost, aux rows with an empty mode, one aux title row the aux client stored
// with no route at all, and a custom endpoint pointed at chatgpt.com. All of it must land on
// one subscription account, priced at API-equivalent value, at each counter's first hour,
// and survive the runtime's normalisation (non-zero tokens, requests and cost).
func TestChatGPTSubscriptionUsage(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	h := filepath.Join(home, ".hermes")
	const codex = "'openai-codex','https://chatgpt.com/backend-api/codex'"
	makeDB(t, h,
		`ALTER TABLE sessions ADD COLUMN model_config TEXT`,
		`INSERT INTO sessions VALUES ('c1','tui','gpt-6-luna',`+f(ts(0))+`,14621,277,19968,0,0,'/Users/x/code/Tally',NULL,`+codex+`,'subscription_included',0,NULL,'included',2,NULL,'{"reasoning_effort":"high"}')`,
		`INSERT INTO session_model_usage VALUES ('c1','gpt-6-luna',`+codex+`,'subscription_included','',2,14621,277,19968,0,103,0,0,'included','none',`+f(ts(0))+`,`+f(ts(26*time.Hour))+`)`,
		`INSERT INTO session_model_usage VALUES ('c1','gpt-6-luna','openai-codex','https://chatgpt.com/backend-api/codex/','','title_generation',1,235,9,0,0,0,0,0,NULL,NULL,`+f(ts(time.Minute))+`,`+f(ts(time.Minute))+`)`,
		`INSERT INTO session_model_usage VALUES ('c1','gpt-6-luna','','','','title_generation',1,230,10,0,0,0,0,0,NULL,NULL,`+f(ts(2*time.Minute))+`,`+f(ts(2*time.Minute))+`)`,
		`INSERT INTO session_model_usage VALUES ('c1','gpt-6.1-sol','custom:work','https://chatgpt.com/backend-api/codex','','',1,1000,50,0,0,0,0,0,NULL,NULL,`+f(ts(3*time.Hour))+`,`+f(ts(3*time.Hour))+`)`,
	)
	res, err := provider{}.Collect(context.Background(), testEnv(home))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Accounts) != 1 {
		t.Fatalf("accounts = %+v", res.Accounts)
	}
	acct := res.Accounts[0]
	if acct.Label != "Hermes Agent · ChatGPT (Codex)" || acct.BillingMode != core.BillingSubscription || acct.AccountKey != core.AccountKey("hermes:openai-codex") {
		t.Fatalf("account = %+v", acct)
	}
	if len(res.Events) != 4 {
		t.Fatalf("events = %d: %+v", len(res.Events), res.Events)
	}
	var tok core.Tokens
	reqs := 0
	for _, e := range res.Events {
		if e.AccountKey != acct.AccountKey {
			t.Fatalf("event on another account: %+v", e)
		}
		// runtime.NormalizeEvent drops all-zero events and events outside the lookback.
		if e.Tokens.Total() == 0 || e.Requests == 0 || e.CostUSD <= 0 || e.Time.Before(t0.Add(-24*time.Hour)) {
			t.Fatalf("event would be dropped or unpriced: %+v", e)
		}
		tok.Add(e.Tokens)
		reqs += e.Requests
	}
	if reqs != 5 || tok.Input != 14621+235+230+1000 || tok.CacheRead != 19968 {
		t.Fatalf("totals: reqs=%d tokens=%+v", reqs, tok)
	}
	ev := byKey(res.Events)
	main := ev["hermes:c1\x1fgpt-6-luna\x1fopenai-codex\x1fhttps://chatgpt.com/backend-api/codex\x1fsubscription_included\x1f"]
	if !main.Time.Equal(t0) || main.Model != "gpt-6-luna" || main.Tokens.Reasoning != 103 || main.Tokens.Output != 174 {
		t.Fatalf("main row = %+v", main) // stable slot = first_seen, not last_seen (+26h)
	}
	// The route-less title row keeps its identity (DedupeKey) but bills to the ChatGPT route.
	if _, ok := ev["hermes:c1\x1fgpt-6-luna\x1f\x1f\x1f\x1ftitle_generation"]; !ok {
		t.Fatalf("route-less aux row missing: %v", res.Events)
	}
}

func TestAuxRouteInference(t *testing.T) {
	main := map[[2]string]row{{"s", "m"}: {provider: "openai-codex", baseURL: "https://chatgpt.com/backend-api/codex"}}
	sess := map[string]sessRoute{"s": {model: "m2", provider: "anthropic"}}
	rows := []row{
		{session: "s", model: "m", task: "title_generation"},           // ← main-loop route of the same model
		{session: "s", model: "m2", task: "compression"},               // ← session route (same model)
		{session: "s", model: "other", task: "vision"},                 // no match: stays unknown
		{session: "s", model: "m", task: "vision", provider: "gemini"}, // recorded route wins
		{session: "s", model: "m"},                                     // main-loop rows are never rewritten
	}
	inferAuxRoutes(rows, main, sess)
	want := []string{"openai-codex", "anthropic", "", "gemini", ""}
	for i, r := range rows {
		if p, _ := r.route(); p != want[i] {
			t.Fatalf("row %d route = %q, want %q", i, p, want[i])
		}
	}
	if classify("openai", "https://chatgpt.com/backend-api/codex").id != "openai-codex" || classify("chatgpt", "").id != "openai-codex" ||
		classify("copilot-acp", "").id != "copilot" || pricingProvider("custom:x", "https://chatgpt.com/backend-api/codex") != "openai" {
		t.Fatal("ChatGPT/alias routes")
	}
}

// TestCodexAppServerOwnedByCodex: turns served by the opt-in codex app-server runtime are
// also in ~/.codex rollouts (originator "hermes"), so the codex provider owns them. The
// per-session codex_thread_id decides, not the home's current config.yaml.
func TestCodexAppServerOwnedByCodex(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	h := filepath.Join(home, ".hermes")
	makeDB(t, h,
		`ALTER TABLE sessions ADD COLUMN model_config TEXT`,
		`INSERT INTO sessions VALUES ('app','cli','gpt-5.5',`+f(ts(0))+`,40,40,0,0,0,NULL,NULL,'openai-codex','',NULL,NULL,NULL,NULL,4,NULL,'{"codex_thread_id":"thr_1"}')`,
		`INSERT INTO session_model_usage VALUES ('app','gpt-5.5','openai-codex','','subscription_included','',1,10,10,0,0,0,0,0,NULL,NULL,`+f(ts(0))+`,`+f(ts(0))+`)`,
		`INSERT INTO session_model_usage VALUES ('app','gpt-5.5-mini','openai-codex','','','title_generation',1,10,10,0,0,0,0,0,NULL,NULL,`+f(ts(0))+`,`+f(ts(0))+`)`,
		// a /model switch to Anthropic inside the same session runs on Hermes' own client
		`INSERT INTO session_model_usage VALUES ('app','claude-opus-5-5','anthropic','','','',1,10,10,0,0,0,0,0,NULL,NULL,`+f(ts(0))+`,`+f(ts(0))+`)`,
		// a direct-HTTP session in a home whose config now opts into the app-server: still Hermes'
		`INSERT INTO sessions VALUES ('http','cli','gpt-5.5',`+f(ts(0))+`,10,10,0,0,0,NULL,NULL,'openai-codex','',NULL,NULL,NULL,NULL,1,NULL,NULL)`,
		`INSERT INTO session_model_usage VALUES ('http','gpt-5.5','openai-codex','','subscription_included','',1,10,10,0,0,0,0,0,NULL,NULL,`+f(ts(0))+`,`+f(ts(0))+`)`)
	os.WriteFile(filepath.Join(h, "config.yaml"), []byte("model:\n  openai_runtime: codex_app_server\n"), 0o600)
	res, _ := provider{}.Collect(context.Background(), testEnv(home))
	keys := map[string]bool{}
	for _, e := range res.Events {
		keys[e.DedupeKey] = true
	}
	if len(res.Events) != 3 || keys["hermes:app\x1fgpt-5.5\x1fopenai-codex\x1f\x1fsubscription_included\x1f"] ||
		keys["hermes:app:residual"] || !keys["hermes:http\x1fgpt-5.5\x1fopenai-codex\x1f\x1fsubscription_included\x1f"] {
		t.Fatalf("events = %v", keys)
	}
	env := testEnv(home)
	env.Options["include_codex_app_server"] = "true"
	if res, _ := (provider{}).Collect(context.Background(), env); len(res.Events) != 5 { // + main row + residual
		t.Fatalf("override events = %d", len(res.Events))
	}
}

func TestAnthropicOAuthBilling(t *testing.T) {
	r := classify("anthropic", "https://api.anthropic.com")
	r.observe(row{provider: "anthropic"}, homeAuth{"anthropic": {oauth: true}})
	if r.account().BillingMode != core.BillingSubscription {
		t.Fatal("oauth-only anthropic should be subscription")
	}
	r.observe(row{provider: "anthropic"}, homeAuth{"anthropic": {apiKey: true}})
	if r.account().BillingMode != core.BillingAPI {
		t.Fatal("api key anthropic should be api")
	}
	if classify("custom", "https://api.example.com/v1").billing != core.BillingAPI || classify("custom:omlx", "http://192.168.1.4:8000").id != "local" {
		t.Fatal("custom routes")
	}
	cl := classify("custom", "https://api.cline.bot/api/v1")
	if cl.id != "cline" || cl.account().BillingMode != core.BillingAPI {
		t.Fatalf("cline route = %+v", cl)
	}
	cl.observe(row{provider: "custom", model: "cline-pass/glm-5.3"}, nil)
	if cl.account().BillingMode != core.BillingSubscription {
		t.Fatal("ClinePass models should mark the Cline route as subscription")
	}
}

func TestReadHomeAuthNoSecrets(t *testing.T) {
	h := t.TempDir()
	os.WriteFile(filepath.Join(h, "auth.json"), []byte(`{"providers":{"openai-codex":{"tokens":{"access_token":"x"}}},
	 "credential_pool":{"anthropic":[{"auth_type":"api_key","access_token":"k"}],"custom:omlx":[{"auth_type":"oauth"}]}}`), 0o600)
	a := readHomeAuth(h, t.TempDir())
	if !a["openai-codex"].oauth || !a["anthropic"].apiKey || a["anthropic"].oauth || !a["custom"].oauth {
		t.Fatalf("auth = %+v", a)
	}
}

// TestClaudeSubscriptionDirectSDK: Hermes' claude-subscription-directsdk plugin drives the
// Claude Pro/Max login through the Claude Code CLI. Its rows (main loop + aux tasks) are one
// subscription account, keyed by the recorded provider id (unchanged from earlier releases so
// already-uploaded hour buckets stay put), priced with the native list-price estimate Hermes
// recorded, else Anthropic list prices.
func TestClaudeSubscriptionDirectSDK(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	h := filepath.Join(home, ".hermes")
	const ds = "'claude-subscription-directsdk-experimental','process://claude-subscription-directsdk-experimental'"
	makeDB(t, h,
		`INSERT INTO sessions VALUES ('d1','tui','claude-opus-5-5[1m]',`+f(ts(0))+`,12,3000,500000,20000,0,'/Users/x/code/Tally',NULL,`+ds+`,NULL,1.5,NULL,'estimated',4,NULL)`,
		`INSERT INTO session_model_usage VALUES ('d1','claude-opus-5-5[1m]',`+ds+`,'','',3,10,2900,500000,20000,800,1.5,0,'estimated','provider_cost_api',`+f(ts(0))+`,`+f(ts(time.Hour))+`)`,
		`INSERT INTO session_model_usage VALUES ('d1','claude-haiku-5-5[1m]',`+ds+`,'','title_generation',1,2,100,0,0,0,0,0,'unknown',NULL,`+f(ts(time.Minute))+`,`+f(ts(time.Minute))+`)`,
	)
	res, err := provider{}.Collect(context.Background(), testEnv(home))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Accounts) != 1 {
		t.Fatalf("accounts = %+v", res.Accounts)
	}
	a := res.Accounts[0]
	if a.AccountKey != core.AccountKey("hermes:claude-subscription-directsdk-experimental") ||
		a.Label != "Hermes Agent · Claude subscription (DirectSDK)" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account = %+v", a)
	}
	if len(res.Events) != 2 {
		t.Fatalf("events = %+v", res.Events)
	}
	for _, e := range res.Events {
		if e.AccountKey != a.AccountKey || e.CostUSD <= 0 {
			t.Fatalf("event = %+v", e)
		}
		if e.Model == "claude-opus-5-5[1m]" && e.CostUSD != 1.5 {
			t.Fatalf("recorded native list-price estimate not kept: %+v", e)
		}
	}
	if pricingProvider("claude-subscription-directsdk", "") != "anthropic" {
		t.Fatal("a renamed (non-experimental) plugin id should still price as anthropic")
	}
}

// TestAnthropicBorrowedClaudeLogin: with no Anthropic API key, Hermes' native anthropic
// provider runs on the borrowed Claude Code login (subscription), not pay-per-token.
func TestAnthropicBorrowedClaudeLogin(t *testing.T) {
	isolate(t)
	billing := func(t *testing.T, setup func(home, h string)) core.Account {
		t.Helper()
		home := t.TempDir()
		h := filepath.Join(home, ".hermes")
		makeDB(t, h,
			`INSERT INTO session_model_usage VALUES ('a1','claude-opus-5-5','anthropic','https://api.anthropic.com','','',2,10,500,9000,100,0,0.4,0,'estimated','official_docs_snapshot',`+f(ts(0))+`,`+f(ts(0))+`)`)
		setup(home, h)
		res, err := provider{}.Collect(context.Background(), testEnv(home))
		if err != nil || len(res.Accounts) != 1 {
			t.Fatalf("collect: %v %+v", err, res)
		}
		return res.Accounts[0]
	}
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	claudeJSON := func(home string) { write(filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"x"}}`) }

	if a := billing(t, func(home, h string) {}); a.BillingMode != core.BillingAPI || a.Label != "Hermes Agent · Anthropic API" {
		t.Fatalf("no Claude login: %+v", a)
	}
	// macOS: Claude Code signed in (token in the Keychain, account in ~/.claude.json), empty .env keys.
	if a := billing(t, func(home, h string) {
		claudeJSON(home)
		write(filepath.Join(h, ".env"), "ANTHROPIC_TOKEN=\nANTHROPIC_API_KEY=\n")
	}); a.BillingMode != core.BillingSubscription || a.Label != "Hermes Agent · Claude (Pro/Max login)" {
		t.Fatalf("borrowed Claude Code login: %+v", a)
	}
	// Linux: credentials file + a stale pool row seeded from a now-empty ANTHROPIC_API_KEY.
	if a := billing(t, func(home, h string) {
		write(filepath.Join(home, ".claude", ".credentials.json"), `{}`)
		write(filepath.Join(h, ".env"), "ANTHROPIC_API_KEY=\n")
		write(filepath.Join(h, "auth.json"), `{"credential_pool":{"anthropic":[{"auth_type":"api_key","source":"env:ANTHROPIC_API_KEY"}]}}`)
	}); a.BillingMode != core.BillingSubscription {
		t.Fatalf("stale env-seeded key row: %+v", a)
	}
	// A real API key wins over the borrowed login (Hermes prunes OAuth rows then).
	if a := billing(t, func(home, h string) {
		claudeJSON(home)
		write(filepath.Join(h, ".env"), "ANTHROPIC_API_KEY=sk-ant-api03-test\n")
	}); a.BillingMode != core.BillingAPI {
		t.Fatalf("api key: %+v", a)
	}
	// ...unless an OAuth token in ANTHROPIC_TOKEN, which Hermes resolves first.
	if a := billing(t, func(home, h string) {
		write(filepath.Join(h, ".env"), "ANTHROPIC_TOKEN=sk-ant-oat01-test\nANTHROPIC_API_KEY=sk-ant-api03-test\n")
	}); a.BillingMode != core.BillingSubscription {
		t.Fatalf("oauth token first: %+v", a)
	}
	// auth.adopt_external_logins: false — Hermes never reads the Claude Code login.
	if a := billing(t, func(home, h string) {
		claudeJSON(home)
		write(filepath.Join(h, "config.yaml"), "auth:\n  adopt_external_logins: false\n")
	}); a.BillingMode != core.BillingAPI {
		t.Fatalf("adoption off: %+v", a)
	}
}

func TestNoStore(t *testing.T) {
	isolate(t)
	if (provider{}).Detect(testEnv(t.TempDir())) {
		t.Fatal("detect without state.db")
	}
}

// TestRealDataAggregates validates read-only against the real Hermes homes on this machine.
// Opt-in: TALLY_REAL=1 go test -run RealData -v ./internal/providers/hermes/
// Prints ONLY aggregates (no paths, prompts, session ids or project names).
func TestRealDataAggregates(t *testing.T) {
	if os.Getenv("TALLY_REAL") != "1" {
		t.Skip("set TALLY_REAL=1 to scan the real ~/.hermes (aggregates only)")
	}
	home, _ := os.UserHomeDir()
	now := time.Now()
	env := &core.Env{Home: home, OS: runtime.GOOS, Now: now, Since: now.AddDate(0, 0, -90), Options: map[string]string{}, Logf: func(string, ...any) {}}
	p := provider{}
	if !p.Detect(env) {
		t.Skip("hermes not detected")
	}
	start := time.Now()
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Logf("collect error: %v", err)
	}
	t.Logf("homes=%d collect took %s", len(homes(env)), time.Since(start).Round(time.Millisecond))
	for _, a := range res.Accounts {
		t.Logf("account: label=%q billing=%s", a.Label, a.BillingMode)
	}
	type agg struct {
		n, reqs int
		tok     core.Tokens
		cost    float64
	}
	by := map[string]*agg{}
	var minT, maxT time.Time
	projects := map[string]bool{}
	for _, e := range res.Events {
		k := e.Model
		a := by[k]
		if a == nil {
			a = &agg{}
			by[k] = a
		}
		a.n++
		a.reqs += e.Requests
		a.tok.Add(e.Tokens)
		a.cost += e.CostUSD
		if minT.IsZero() || e.Time.Before(minT) {
			minT = e.Time
		}
		if e.Time.After(maxT) {
			maxT = e.Time
		}
		projects[e.Project] = true
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a := by[k]
		t.Logf("model=%s events=%d requests=%d in=%d out=%d cr=%d cw=%d rs=%d cost=$%.2f", k, a.n, a.reqs, a.tok.Input, a.tok.Output, a.tok.CacheRead, a.tok.CacheWrite, a.tok.Reasoning, a.cost)
	}
	t.Logf("events=%d distinct_projects=%d range=%s..%s", len(res.Events), len(projects), minT.Format(time.RFC3339), maxT.Format(time.RFC3339))
}
