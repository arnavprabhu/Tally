package uraioncode

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

// schema is the subset of UraionCode's uraioncode.db (uraion-core storage.rs and
// usage/mod.rs) the provider reads.
const schema = `
CREATE TABLE project (id TEXT PRIMARY KEY, worktree TEXT NOT NULL, vcs TEXT, time_created INTEGER NOT NULL,
  time_updated INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE session (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, parent_id TEXT, directory TEXT NOT NULL,
  title TEXT NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, time_created INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL,
  time_created INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT NOT NULL, time_updated INTEGER NOT NULL);`

const ledgerSchema = `
CREATE TABLE usage (part_id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL,
  root_id TEXT NOT NULL, project_id TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '',
  model_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, time INTEGER NOT NULL, gen_ms INTEGER NOT NULL DEFAULT 0,
  input INTEGER NOT NULL DEFAULT 0, output INTEGER NOT NULL DEFAULT 0, reasoning INTEGER NOT NULL DEFAULT 0,
  cache_read INTEGER NOT NULL DEFAULT 0, cache_write INTEGER NOT NULL DEFAULT 0, cost REAL NOT NULL DEFAULT 0);
CREATE INDEX usage_time ON usage(time);`

var t0 = time.Date(2026, 11, 14, 14, 30, 0, 0, time.UTC)

func ms(d time.Duration) int64 { return t0.Add(d).UnixMilli() }

func isolate(t *testing.T) {
	for _, k := range []string{"URAIONCODE_DATA_DIR", "URAIONCODE_CONFIG_DIR", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "CODEX_HOME"} {
		t.Setenv(k, "")
	}
}

func dataDir(home string) string { return filepath.Join(home, ".local", "share", "uraioncode") }

func makeDB(t *testing.T, dir string, stmts ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: dbFile(dir)}).EscapedPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v: %s", err, s)
		}
	}
}

func testEnv(home string) *core.Env {
	return &core.Env{Home: home, Now: t0.Add(24 * time.Hour), Since: t0.Add(-24 * time.Hour), Options: map[string]string{}, Logf: func(string, ...any) {}}
}

// sessions: s1 in the Tally repo with subagent s1a, s2 in no project from ~/scratch/demo,
// s3 from the home directory, s4 a Cowork task.
func sessions(home string) []string {
	return []string{
		`INSERT INTO project VALUES ('p1','/Users/x/code/Tally','git',0,0,'{}'), ('global','/',NULL,0,0,'{}'), ('cowork','',NULL,0,0,'{}')`,
		`INSERT INTO session VALUES ('s1','p1',NULL,'/Users/x/code/Tally','t',0,0,'{}'), ('s1a','p1','s1','/Users/x/code/Tally','t',0,0,'{}'),
		  ('s2','global',NULL,'/Users/x/scratch/demo','t',0,0,'{}'), ('s3','global',NULL,'` + home + `','t',0,0,'{}'),
		  ('s4','cowork',NULL,'/Users/x/.local/share/uraioncode/cowork/tasks/abc','t',0,0,'{}')`,
	}
}

type step struct {
	part, session, root, project, provider, model, kind string
	at                                                  time.Duration
	in, out, reasoning, cr, cw                          int64
	cost                                                float64
}

var steps = []step{
	{"a", "s1", "s1", "p1", "chatgpt", "gpt-6.1-sol", "plan", 0, 1000, 200, 50, 9000, 0, 0},
	{"b", "s1a", "s1", "p1", "chatgpt", "gpt-6-luna", "plan", time.Minute, 300, 40, 0, 0, 0, 0},
	{"c", "s2", "s2", "global", "claude", "claude-opus-5-5", "estimate", time.Hour, 500, 100, 0, 4000, 300, 0.42},
	{"d", "s2", "s2", "global", "claude-code", "claude-fable-5-2", "reported", 2 * time.Hour, 800, 90, 0, 0, 0, 0.9},
	{"e", "s3", "s3", "global", "openrouter", "anthropic/claude-sonnet-4.5", "metered", 3 * time.Hour, 700, 60, 0, 0, 0, 0.0123},
	{"f", "s4", "s4", "cowork", "omlx", "Uraion-Cyber-V1.0-Q4_K_XL", "unpriced", 4 * time.Hour, 4000, 100, 20, 0, 0, 0},
	{"g", "s1", "s1", "p1", "uraion-local", "uraion-cyber", "local", 5 * time.Hour, 100, 10, 0, 0, 0, 0},
	{"old", "s1", "s1", "p1", "chatgpt", "gpt-6.1-sol", "plan", -72 * time.Hour, 999, 9, 0, 0, 0, 0},
	{"zero", "s1", "s1", "p1", "chatgpt", "gpt-6.1-sol", "plan", 6 * time.Hour, 0, 0, 0, 0, 0, 0},
}

func ledgerRows() []string {
	var out []string
	for _, s := range steps {
		out = append(out, fmt.Sprintf(`INSERT INTO usage VALUES ('%s','m-%s','%s','%s','%s','%s','%s','%s',%d,0,%d,%d,%d,%d,%d,%g)`,
			s.part, s.part, s.session, s.root, s.project, s.provider, s.model, s.kind, ms(s.at), s.in, s.out, s.reasoning, s.cr, s.cw, s.cost))
	}
	return out
}

func partRows() []string {
	var out []string
	for _, s := range steps {
		out = append(out,
			fmt.Sprintf(`INSERT INTO message VALUES ('m-%s','%s',%d,'{"role":"assistant","providerID":"%s","modelID":"%s"}')`,
				s.part, s.session, ms(s.at), s.provider, s.model),
			fmt.Sprintf(`INSERT INTO part VALUES ('%s','m-%s','%s',%d,'{"type":"step-finish","cost":%g,"tokens":{"input":%d,"output":%d,"reasoning":%d,"cache":{"read":%d,"write":%d}}}')`,
				s.part, s.part, s.session, ms(s.at), s.cost, s.in, s.out, s.reasoning, s.cr, s.cw),
		)
	}
	out = append(out, `INSERT INTO part VALUES ('text1','m-a','s1',0,'{"type":"text","text":"SECRET PROMPT"}')`)
	return out
}

func byKey(evs []core.UsageEvent) map[string]core.UsageEvent {
	m := map[string]core.UsageEvent{}
	for _, e := range evs {
		m[strings.TrimPrefix(e.DedupeKey, "uraioncode:")] = e
	}
	return m
}

func accounts(res *core.Result) map[string]core.Account {
	m := map[string]core.Account{}
	for _, a := range res.Accounts {
		m[a.Label] = a
	}
	return m
}

func collect(t *testing.T, env *core.Env) *core.Result {
	t.Helper()
	res, err := provider{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func checkSteps(t *testing.T, res *core.Result, home string) {
	t.Helper()
	ev := byKey(res.Events)
	if len(ev) != 6 {
		t.Fatalf("want 6 events (a b c e f g), got %d: %v", len(ev), keys(ev))
	}
	for _, k := range []string{"d", "old", "zero"} {
		if _, ok := ev[k]; ok {
			t.Errorf("event %q should be skipped", k)
		}
	}

	a := ev["a"]
	if a.Tokens != (core.Tokens{Input: 1000, Output: 200, Reasoning: 50, CacheRead: 9000}) || a.Requests != 1 {
		t.Errorf("a tokens: %+v", a.Tokens)
	}
	if want := pricing.CostAt("openai", "gpt-6.1-sol", a.Time, a.Tokens); want <= 0 || a.CostUSD != want {
		t.Errorf("a cost %v, want openai list price %v", a.CostUSD, want)
	}
	if a.Project != "Tally" || ev["b"].Project != "Tally" {
		t.Errorf("worktree project: %q %q", a.Project, ev["b"].Project)
	}
	if ev["c"].Project != "demo" || ev["e"].Project != "" || ev["f"].Project != "cowork" {
		t.Errorf("projects: c=%q e=%q f=%q", ev["c"].Project, ev["e"].Project, ev["f"].Project)
	}
	if ev["c"].CostUSD != 0.42 || ev["e"].CostUSD != 0.0123 {
		t.Errorf("recorded cost: c=%v e=%v", ev["c"].CostUSD, ev["e"].CostUSD)
	}
	if ev["f"].CostUSD != 0 || ev["g"].CostUSD != 0 {
		t.Errorf("local models are free: f=%v g=%v", ev["f"].CostUSD, ev["g"].CostUSD)
	}
	if !ev["a"].Time.Equal(t0) || ev["a"].Source != core.SourceLocalLog {
		t.Errorf("a time/source: %v %s", ev["a"].Time, ev["a"].Source)
	}

	acc := accounts(res)
	want := map[string]string{
		"UraionCode · ChatGPT subscription": core.BillingSubscription,
		"UraionCode · Claude subscription":  core.BillingSubscription,
		"UraionCode · OpenRouter":           core.BillingAPI,
		"UraionCode · Local models":         core.BillingFree,
	}
	if len(acc) != len(want) {
		t.Errorf("accounts: %v", acc)
	}
	for label, mode := range want {
		a, ok := acc[label]
		if !ok || a.BillingMode != mode || a.PlanMonthlyUSD != nil {
			t.Errorf("account %q: %+v", label, a)
		}
	}
	if ev["a"].AccountKey != acc["UraionCode · ChatGPT subscription"].AccountKey ||
		ev["f"].AccountKey != ev["g"].AccountKey ||
		ev["f"].AccountKey != acc["UraionCode · Local models"].AccountKey {
		t.Error("events not attached to their route accounts")
	}
}

func keys(m map[string]core.UsageEvent) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func writeConfig(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "uraioncode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{
  // oMLX on this Mac
  "provider": {
    "omlx": { "options": { "baseURL": "http://127.0.0.1:8000/v1", "apiKey": "SECRET" }, },
    "remote": { "options": { "baseURL": "https://llm.example.com/v1" } },
  },
}`
	if err := os.WriteFile(filepath.Join(dir, "uraioncode.jsonc"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCollectLedger(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema, ledgerSchema}, sessions(home)...), ledgerRows()...)...)
	writeConfig(t, home)
	env := testEnv(home)
	if !(provider{}).Detect(env) {
		t.Fatal("not detected")
	}
	checkSteps(t, collect(t, env), home)
}

// Ledger rows outlive their sessions; usage of a deleted session keeps its project.
func TestLedgerSurvivesDeletedSession(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema, ledgerSchema}, sessions(home)[0]), ledgerRows()...)...)
	ev := byKey(collect(t, testEnv(home)).Events)
	if ev["a"].Project != "Tally" || ev["c"].Project != "" || ev["c"].Tokens.Input != 500 {
		t.Errorf("deleted sessions: a=%+v c=%+v", ev["a"], ev["c"])
	}
}

func TestCollectPartsBeforeLedger(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema}, sessions(home)...), partRows()...)...)
	writeConfig(t, home)
	checkSteps(t, collect(t, testEnv(home)), home)
}

func TestIncludePassthrough(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema, ledgerSchema}, sessions(home)...), ledgerRows()...)...)
	env := testEnv(home)
	env.Options["include_claude_code"] = "true"
	res := collect(t, env)
	d, ok := byKey(res.Events)["d"]
	if !ok || d.CostUSD != 0.9 || accounts(res)["UraionCode · Claude Code"].BillingMode != core.BillingSubscription {
		t.Errorf("passthrough: %+v %v", d, accounts(res))
	}
}

func TestLocalWithoutConfig(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema, ledgerSchema}, sessions(home)...), ledgerRows()...)...)
	ev := byKey(collect(t, testEnv(home)).Events)
	if ev["f"].AccountKey != ev["g"].AccountKey {
		t.Error("omlx is a known local runtime even without a loopback baseURL")
	}
	if got := classify("remote", "unpriced", loopbackProviders(testEnv(home))); got.id != "remote" || got.billing != core.BillingUnknown {
		t.Errorf("remote unpriced provider: %+v", got)
	}
}

func TestDataDirOverride(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	custom := filepath.Join(t.TempDir(), "uc")
	t.Setenv("URAIONCODE_DATA_DIR", custom)
	makeDB(t, custom, append(append([]string{schema, ledgerSchema}, sessions(home)...), ledgerRows()...)...)
	makeDB(t, dataDir(home), append(append([]string{schema, ledgerSchema}, sessions(home)...), ledgerRows()...)...)
	env := testEnv(home)
	if got := dataDirs(env); len(got) != 2 {
		t.Fatalf("dirs: %v", got)
	}
	res := collect(t, env)
	if len(res.Events) != 12 {
		t.Errorf("both stores read (the runtime dedupes by part id): %d", len(res.Events))
	}
}

func TestNotDetected(t *testing.T) {
	isolate(t)
	if (provider{}).Detect(testEnv(t.TempDir())) {
		t.Error("detected without a database")
	}
}

func writeSnapshot(t *testing.T, home string) {
	t.Helper()
	snap := fmt.Sprintf(`{"updated":%d,"rateLimits":{"primary":{"usedPercent":8.0,"windowMinutes":10080,"label":"weekly","resetsAt":%d},
	  "secondary":{"usedPercent":61.5,"windowMinutes":300,"label":"5h","resetsAt":%d},
	  "credits":{"hasCredits":true,"unlimited":false,"balance":"12.5"},"activeLimit":"codex"}}`,
		ms(0), t0.Add(72*time.Hour).Unix(), t0.Add(time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(dataDir(home), "chatgpt-ratelimits.json"), []byte(snap), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestChatGPTLimits(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), schema, ledgerSchema)
	writeSnapshot(t, home)
	env := testEnv(home)
	env.Now = t0.Add(30 * time.Minute)
	res := collect(t, env)
	lim := map[string]core.Limit{}
	for _, l := range res.Limits {
		lim[l.Window] = l
	}
	if len(lim) != 3 || *lim["weekly"].UsedPercent != 8 || *lim["session"].UsedPercent != 61.5 || *lim["credits"].Limit != 12.5 {
		t.Fatalf("limits: %+v", res.Limits)
	}
	acc := accounts(res)["UraionCode · ChatGPT subscription"]
	if acc.AccountKey == "" || lim["weekly"].AccountKey != acc.AccountKey {
		t.Errorf("limits need their account: %+v", res.Accounts)
	}

	env.Now = t0.Add(2 * time.Hour) // the 5-hour window reset since the last turn
	for _, l := range collect(t, env).Limits {
		if l.Window == "session" && (*l.UsedPercent != 0 || l.ResetsAt != nil) {
			t.Errorf("rolled-over window: %+v", l)
		}
	}

	codex := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codex, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codex, "auth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := collect(t, env); len(res.Limits) != 0 || len(res.Accounts) != 0 {
		t.Errorf("Codex CLI signed in: its provider reports these windows: %+v", res.Limits)
	}
	env.Options["chatgpt_limits"] = "on"
	if res := collect(t, env); len(res.Limits) != 3 {
		t.Errorf("chatgpt_limits=on: %+v", res.Limits)
	}
}

func TestOnlyNumbersLeave(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	makeDB(t, dataDir(home), append(append([]string{schema}, sessions(home)...), partRows()...)...)
	writeConfig(t, home)
	res := collect(t, testEnv(home))
	dump := fmt.Sprintf("%+v", res)
	for _, s := range []string{"SECRET", "/Users/x", home} {
		if strings.Contains(dump, s) {
			t.Errorf("result contains %q", s)
		}
	}
}
