package antigravity

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
	_ "modernc.org/sqlite"
)

func TestParseProcessesAndPorts(t *testing.T) {
	ps := ` 101 /Applications/Antigravity.app/Contents/Resources/bin/language_server_macos_arm --app_data_dir antigravity --csrf_token abc-123 --extension_server_port 52100 --extension_server_csrf_token ext-9
 102 /usr/bin/language_server --random
 103 /Users/x/.local/bin/agy
 104 /Applications/Antigravity.app/Contents/Resources/bin/language_server_macos_arm --app_data_dir antigravity
`
	s := parseProcesses(ps)
	if len(s) != 2 || s[0].csrf != "abc-123" || s[0].extPort != 52100 || s[0].extCSRF != "ext-9" || !s[1].cli {
		t.Fatalf("%+v", s)
	}
	ports := parsePorts("language 101 me 12u IPv4 0x1 0t0 TCP 127.0.0.1:52101 (LISTEN)\nlanguage 101 me 13u IPv4 0x2 0t0 TCP 127.0.0.1:52102 (LISTEN)\n")
	if len(ports) != 2 || ports[0] != 52101 {
		t.Fatal(ports)
	}
}

func TestCollectViaExtensionPort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Codeium-Csrf-Token") != "ext-9" {
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case pathUserStatus:
			io.WriteString(w, `{"userStatus":{"email":"me@gmail.test","planStatus":{"planInfo":{"planName":"Google AI Pro"}}}}`)
		case pathQuotaSummary:
			if body["forceRefresh"] != true {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"response":{"groups":[
			 {"displayName":"Gemini Models","buckets":[{"bucketId":"g5h","displayName":"Five-hour limit","remainingFraction":0.75,"resetTime":"2026-10-26T18:00:00Z","window":"five_hour"},{"bucketId":"gw","displayName":"Weekly limit","remaining":{"case":"remainingFraction","value":0.4},"window":"weekly"}]},
			 {"displayName":"Claude and GPT models","buckets":[{"bucketId":"cw","displayName":"Weekly limit","remainingFraction":1,"window":"weekly"},{"bucketId":"off","disabled":true,"remainingFraction":0}]}]}}`)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	origLP, origPorts := listProcesses, listPorts
	defer func() { listProcesses, listPorts = origLP, origPorts }()
	listProcesses = func(context.Context) (string, error) {
		return " 7 /x/antigravity/bin/language_server --csrf_token main --extension_server_port " + strconv.Itoa(port) + " --extension_server_csrf_token ext-9\n", nil
	}
	listPorts = func(context.Context, int) (string, error) { return "", nil }
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "me@gmail.test" || res.Accounts[0].PlanName != "Google AI Pro" || len(res.Limits) != 3 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if l := res.Limits[0]; l.Window != "gemini_models:five_hour" || *l.UsedPercent != 25 || l.ResetsAt == nil {
		t.Fatalf("%+v", l)
	}
	if *res.Limits[1].UsedPercent != 60 || *res.Limits[2].UsedPercent != 0 {
		t.Fatalf("%+v", res.Limits)
	}
}

func TestUserStatusFallback(t *testing.T) {
	st := map[string]any{}
	json.Unmarshal([]byte(`{"userStatus":{"email":"a@b","cascadeModelConfigData":{"clientModelConfigs":[{"label":"Claude Sonnet","modelOrAlias":{"model":"MODEL_CLAUDE"},"quotaInfo":{"remainingFraction":0.2}}]}}}`), &st)
	res, err := parseUserStatus(st)
	if err != nil || *res.Limits[0].UsedPercent != 80 || res.Limits[0].Window != "model:model_claude" {
		t.Fatal(err, res)
	}
}

func TestCollectFallsBackToAgyCLIOn401AndNonTLS(t *testing.T) {
	// Port 1: TLS server rejecting tokenless requests with 401 (like agy >= 1.2.2).
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"code":"unauthenticated","message":"unauthenticated: missing CSRF token"}`)
	}))
	defer tlsSrv.Close()
	tlsPort := tlsSrv.Listener.Addr().(*net.TCPAddr).Port

	// Port 2: Plain-HTTP listener (causes TLS handshake failure when probed over https://).
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer plainSrv.Close()
	plainPort := plainSrv.Listener.Addr().(*net.TCPAddr).Port

	origLP, origPorts, origFind, origRun := listProcesses, listPorts, findCLI, runCLI
	defer func() { listProcesses, listPorts, findCLI, runCLI = origLP, origPorts, origFind, origRun }()

	listProcesses = func(context.Context) (string, error) {
		return " 98008 agy --dangerously-skip-permissions\n", nil
	}
	listPorts = func(context.Context, int) (string, error) {
		return "agy 98008 me 10u IPv4 0x1 0t0 TCP 127.0.0.1:" + strconv.Itoa(tlsPort) + " (LISTEN)\n" +
			"agy 98008 me 11u IPv4 0x2 0t0 TCP 127.0.0.1:" + strconv.Itoa(plainPort) + " (LISTEN)\n", nil
	}

	// First check without agy binary: preserves HTTP 401 rather than masking it with plainPort's TLS error.
	findCLI = func(*core.Env) string { return "" }
	if _, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, "")); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected HTTP 401 error, got %v", err)
	}

	// Now with agy CLI available: falls back to `agy -p /usage --output-format json`.
	findCLI = func(*core.Env) string { return "/fake/agy" }
	runCLI = func(context.Context, string) (string, error) {
		return `{
			"status": "SUCCESS",
			"command": {
				"name": "usage",
				"data": {
					"groups": [
						{
							"name": "Gemini Models",
							"buckets": [
								{"id": "gemini-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 0.73, "reset_time": "2026-11-21T01:09:40Z"},
								{"id": "gemini-5h", "name": "Five Hour Limit Remaining", "window": "5h", "remaining_fraction": 0.98, "reset_time": "2026-11-16T03:07:21Z"}
							]
						},
						{
							"name": "Claude and GPT models",
							"buckets": [
								{"id": "3p-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 1, "reset_time": "2026-11-22T22:09:06Z"}
							]
						}
					]
				}
			}
		}`, nil
	}

	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limits) != 3 {
		t.Fatalf("expected 3 limits, got %d: %+v", len(res.Limits), res.Limits)
	}
	if l := res.Limits[0]; l.Window != "gemini_models:weekly" || *l.UsedPercent != 27 || l.ResetsAt == nil {
		t.Fatalf("unexpected first limit: %+v", l)
	}
	if l := res.Limits[1]; l.Window != "gemini_models:5h" || *l.UsedPercent < 1.9 || *l.UsedPercent > 2.1 {
		t.Fatalf("unexpected second limit: %+v", l)
	}
	if l := res.Limits[2]; l.Window != "claude_and_gpt_models:weekly" || *l.UsedPercent != 0 {
		t.Fatalf("unexpected third limit: %+v", l)
	}
}

func TestRunAgyUsageAbortsOnAuthPrompt(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "agy")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'Authentication required. Please visit the URL to log in:'\nsleep 20\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := runAgyUsage(context.Background(), script)
	if err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Fatalf("expected not logged in error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("expected fast abort on auth prompt, took %v", elapsed)
	}
}

func TestAuthWatchWriterSplitChunks(t *testing.T) {
	var hits atomic.Int32
	w := &authWatchWriter{onAuth: func() { hits.Add(1) }}
	_, _ = w.Write([]byte("Auth"))
	_, _ = w.Write([]byte("entication "))
	_, _ = w.Write([]byte("required.\n"))
	if hits.Load() != 1 {
		t.Fatalf("expected 1 trigger across split writes, got %d", hits.Load())
	}
}

func protoTimestamp(sec int64) []byte {
	return idekit.ProtoAppendVarint(nil, 1, uint64(sec))
}

func protoGenTurn(model, label, stepUUID, botID, respID string, input, cacheRead, reasoning, output uint64, embeddedTS int64) []byte {
	var usage []byte
	usage = idekit.ProtoAppendVarint(usage, 2, input)
	if cacheRead > 0 {
		usage = idekit.ProtoAppendVarint(usage, 5, cacheRead)
	}
	if botID != "" {
		usage = idekit.ProtoAppendBytes(usage, 7, []byte(botID))
	}
	if reasoning > 0 {
		usage = idekit.ProtoAppendVarint(usage, 9, reasoning)
	}
	usage = idekit.ProtoAppendVarint(usage, 10, output)
	if respID != "" {
		usage = idekit.ProtoAppendBytes(usage, 11, []byte(respID))
	}

	var chat []byte
	chat = idekit.ProtoAppendBytes(chat, 4, usage)
	if embeddedTS > 0 {
		gen := idekit.ProtoAppendBytes(nil, 4, protoTimestamp(embeddedTS))
		chat = idekit.ProtoAppendBytes(chat, 9, gen)
	}
	if model != "" {
		chat = idekit.ProtoAppendBytes(chat, 19, []byte(model))
	}
	if label != "" {
		chat = idekit.ProtoAppendBytes(chat, 21, []byte(label))
	}

	var root []byte
	root = idekit.ProtoAppendBytes(root, 1, chat)
	if stepUUID != "" {
		root = idekit.ProtoAppendBytes(root, 4, []byte(stepUUID))
	}
	return root
}

func protoStepMeta(sec int64, botID, stepUUID string) []byte {
	var b []byte
	b = idekit.ProtoAppendBytes(b, 1, protoTimestamp(sec))
	if botID != "" {
		b = idekit.ProtoAppendBytes(b, 9, idekit.ProtoAppendBytes(nil, 7, []byte(botID)))
	}
	if stepUUID != "" {
		b = idekit.ProtoAppendBytes(b, 12, []byte(stepUUID))
	}
	return b
}

func TestCollectLogsFromConversationDB(t *testing.T) {
	home := t.TempDir()
	convDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Foreign DB without gen_metadata should be ignored cleanly.
	foreignPath := filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db")
	fdb, err := sql.Open("sqlite", foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fdb.Exec("CREATE TABLE summaries (id TEXT PRIMARY KEY)")
	fdb.Close()

	dbPath := filepath.Join(convDir, "sess-1.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB)",
		"CREATE TABLE steps (idx INTEGER PRIMARY KEY, metadata BLOB)",
		"CREATE TABLE trajectory_metadata_blob (id TEXT PRIMARY KEY, data BLOB)",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	tblob := idekit.ProtoAppendBytes(nil, 7, []byte("file:///Users/me/Projects/Tally"))
	if _, err := db.Exec("INSERT INTO trajectory_metadata_blob (id, data) VALUES ('main', ?)", tblob); err != nil {
		t.Fatal(err)
	}

	ts1 := int64(1794690442)
	ts2 := int64(1794690500)
	// Row 0: timestamp recovered from steps via botID; Row 1: inherits model via label + embedded ts;
	// Row 2: duplicate responseID should be deduplicated.
	_, err = db.Exec("INSERT INTO gen_metadata (idx, data) VALUES (?, ?), (?, ?), (?, ?)",
		0, protoGenTurn("gemini-3.8-flash", "Gemini 3.8 Flash", "step-1", "bot-1", "resp-1", 1000, 200, 50, 80, 0),
		1, protoGenTurn("", "Gemini 3.8 Flash", "step-2", "", "resp-2", 500, 0, 10, 40, ts2),
		2, protoGenTurn("gemini-3.8-flash", "Gemini 3.8 Flash", "step-1", "bot-1", "resp-1", 1000, 200, 50, 80, 0),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO steps (idx, metadata) VALUES (?, ?)", 0, protoStepMeta(ts1, "bot-1", "step-1")); err != nil {
		t.Fatal(err)
	}
	db.Close()

	env := idekit.TestEnv(home, nil, "")
	env.Since = time.Unix(ts1-10, 0).UTC()

	// Even when quota fails, collect returns local events alongside the quota error.
	origLP, origFind := listProcesses, findCLI
	defer func() { listProcesses, findCLI = origLP, origFind }()
	listProcesses = func(context.Context) (string, error) { return "", nil }
	findCLI = func(*core.Env) string { return "" }

	res, err := collect(context.Background(), env)
	if err == nil {
		t.Fatal("expected quota error when no server or CLI is available")
	}
	if res == nil || len(res.Events) != 2 {
		t.Fatalf("expected 2 deduplicated events, got %+v", res)
	}
	e0, e1 := res.Events[0], res.Events[1]
	if e0.Model != "gemini-3.8-flash" || e0.Project != "Tally" || e0.Time.Unix() != ts1 || e0.Tokens.Total() != 1330 || e0.CostUSD <= 0 {
		t.Fatalf("unexpected first event: %+v", e0)
	}
	if e1.Model != "gemini-3.8-flash" || e1.Time.Unix() != ts2 || e1.DedupeKey != "sess-1:resp-2" {
		t.Fatalf("unexpected second event: %+v", e1)
	}
}

// writeConversationDB writes a minimal conversation DB with one usage turn.
func writeConversationDB(t *testing.T, path, respID string, ts int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO gen_metadata (idx, data) VALUES (0, ?)",
		protoGenTurn("gemini-3.8-flash", "", "step-1", "", respID, 100, 0, 0, 10, ts)); err != nil {
		t.Fatal(err)
	}
}

// `agy acp` keeps its conversations in antigravity-acp/, and T3 Code runs it with a
// private --gemini-dir under ~/.t3: both must be read, and detected on their own.
func TestCollectLogsFromACPAndT3GeminiDirs(t *testing.T) {
	home := t.TempDir()
	ts := int64(1794690442)
	t3 := filepath.Join(home, ".t3", "userdata", "providers", "antigravity", "ac0a3dfd")
	writeConversationDB(t, filepath.Join(t3, "antigravity-acp", "conversations", "t3-acp.db"), "resp-t3", ts)
	env := idekit.TestEnv(home, nil, "")

	origFind := findCLI
	defer func() { findCLI = origFind }()
	findCLI = func(*core.Env) string { return "" }
	p, _ := core.Get(id)
	if !p.Detect(env) {
		t.Fatal("a T3 Code gemini dir alone must detect Antigravity")
	}

	writeConversationDB(t, filepath.Join(home, ".gemini", "antigravity-acp", "conversations", "acp.db"), "resp-acp", ts+1)
	writeConversationDB(t, filepath.Join(home, ".gemini", "antigravity-cli", "conversations", "cli.db"), "resp-cli", ts+2)
	writeConversationDB(t, filepath.Join(t3, "antigravity-cli", "conversations", "t3-cli.db"), "resp-t3cli", ts+3)

	got := map[string]bool{}
	for _, ev := range collectLogs(context.Background(), env) {
		got[ev.DedupeKey] = true
	}
	for _, k := range []string{"t3-acp:resp-t3", "acp:resp-acp", "cli:resp-cli", "t3-cli:resp-t3cli"} {
		if !got[k] {
			t.Errorf("missing %s; got %v", k, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("want 4 events, got %v", got)
	}
}
