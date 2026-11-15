package antigravity

import (
	"context"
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
