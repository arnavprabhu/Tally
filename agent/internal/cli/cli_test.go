package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
)

type cliProv struct{}

func (cliProv) Info() core.Info {
	return core.Info{ID: "zzcli", Name: "ZZ CLI", Kinds: []core.Kind{core.KindAPIKey}, EnvKeys: []string{"ZZCLI_KEY"}, DefaultOn: true}
}
func (cliProv) Detect(e *core.Env) bool { return e.APIKey() != "" }
func (cliProv) Collect(_ context.Context, e *core.Env) (*core.Result, error) {
	return &core.Result{
		Accounts: []core.Account{{AccountKey: core.AccountKey("me@x.com"), Label: "me@x.com", BillingMode: core.BillingAPI}},
		Events: []core.UsageEvent{{AccountKey: core.AccountKey("me@x.com"), Model: "gpt-5", Time: e.Now.Add(-time.Hour),
			Source: core.SourceProviderAPI, Tokens: core.Tokens{Input: 1000, Output: 100}, Requests: 2}},
	}, nil
}

func init() { core.Register(cliProv{}) }

func run(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	stdout, stderr = &out, &errb
	defer func() { stdout, stderr = os.Stdout, os.Stderr }()
	if stdin != "" {
		r, w, _ := os.Pipe()
		io.WriteString(w, stdin)
		w.Close()
		old := os.Stdin
		os.Stdin = r
		defer func() { os.Stdin = old }()
	}
	code := Main(args, Build{Version: "0.1.0", DefaultServer: "http://127.0.0.1:1"})
	return out.String(), errb.String(), code
}

func TestLoginKeysSync(t *testing.T) {
	t.Setenv("TALLY_CONFIG_DIR", t.TempDir())
	t.Setenv("TALLY_STATE_DIR", t.TempDir())
	t.Setenv("TALLY_SERVER", "")
	t.Setenv("TALLY_TOKEN", "")
	t.Setenv("ZZCLI_KEY", "")

	var mu sync.Mutex
	var ingests []map[string]any
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/device/start":
			io.WriteString(w, `{"device_code":"dc","user_code":"WXYZ-2345","verification_uri":"`+"http://"+r.Host+`/device","verification_uri_complete":"http://`+r.Host+`/device?code=WXYZ-2345","expires_in":900,"interval":1}`)
		case "/api/device/poll":
			polls++
			if polls == 1 {
				w.WriteHeader(428)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"token":"tly_cli","device_id":"d-123456789","user":{"email":"me@x.com","name":"Me"}}`)
		case "/api/ingest":
			if r.Header.Get("Authorization") != "Bearer tly_cli" {
				w.WriteHeader(401)
				return
			}
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			ingests = append(ingests, m)
			io.WriteString(w, `{"ok":true,"accepted":{"usage":1,"limits":0},"server_time":"x"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	// sync before login fails cleanly.
	if _, errOut, code := run(t, "", "sync"); code != 1 || !strings.Contains(errOut, "tally login") {
		t.Fatalf("sync before login: %d %q", code, errOut)
	}

	out, errOut, code := run(t, "", "login", "--server", srv.URL, "--no-browser")
	if code != 0 {
		t.Fatalf("login failed: %s %s", out, errOut)
	}
	if !strings.Contains(out, "WXYZ-2345") || !strings.Contains(out, "logged in as me@x.com") {
		t.Fatalf("login output: %s", out)
	}
	cfg, _ := config.Load()
	if cfg.Token != "tly_cli" || cfg.DeviceID != "d-123456789" || cfg.Server != srv.URL || cfg.UserEmail != "me@x.com" {
		t.Fatalf("saved config: %+v", cfg)
	}
	if st, _ := os.Stat(config.Path()); st.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", st.Mode().Perm())
	}

	// keys set from piped stdin, then ls masks it.
	if out, errOut, code := run(t, "zz-secret-key-1234567890\n", "keys", "set", "zzcli"); code != 0 || !strings.Contains(out, "saved key for zzcli") {
		t.Fatalf("keys set: %d %s %s", code, out, errOut)
	}
	out, _, _ = run(t, "", "keys", "ls")
	if strings.Contains(out, "zz-secret-key-1234567890") || !strings.Contains(out, "zzcli") || !strings.Contains(out, "config") {
		t.Fatalf("keys ls: %s", out)
	}

	out, _, _ = run(t, "", "providers", "--detected")
	if !strings.Contains(out, "zzcli") || !strings.Contains(out, "key: config") {
		t.Fatalf("providers: %s", out)
	}

	out, errOut, code = run(t, "", "sync")
	if code != 0 {
		t.Fatalf("sync: %s %s", out, errOut)
	}
	if len(ingests) != 1 {
		t.Fatalf("ingests %d", len(ingests))
	}
	u := ingests[0]["usage"].([]any)
	if len(u) != 1 || u[0].(map[string]any)["source"] != "provider_api" || u[0].(map[string]any)["requests"].(float64) != 2 {
		t.Fatalf("usage %v", u)
	}

	// dry-run prints valid JSON payload to stdout.
	out, _, code = run(t, "", "sync", "--dry-run", "--full")
	var p map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &p) != nil || len(p["usage"].([]any)) != 1 {
		t.Fatalf("dry-run output: %s", out)
	}

	// disable → sync no longer runs it.
	run(t, "", "providers", "disable", "zzcli")
	out, _, _ = run(t, "", "sync", "--json")
	if strings.Contains(out, `"id": "zzcli"`) {
		t.Fatalf("disabled provider ran: %s", out)
	}
	if _, _, code := run(t, "", "providers", "enable", "nope"); code == 0 {
		t.Fatal("enabling unknown provider should fail")
	}

	out, _, _ = run(t, "", "status")
	if !strings.Contains(out, "me@x.com") || !strings.Contains(out, "last sync") {
		t.Fatalf("status: %s", out)
	}

	run(t, "", "keys", "rm", "zzcli")
	run(t, "", "logout")
	cfg, _ = config.Load()
	if cfg.Token != "" || cfg.Providers["zzcli"].APIKey != "" {
		t.Fatalf("after logout/rm: %+v", cfg)
	}
}

func TestVersionLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{{"0.1.0", "0.1.1", true}, {"0.2.0", "0.1.9", false}, {"0.1.0", "0.1.0", false}, {"dev", "9.9.9", false}, {"0.1", "0.1.0", false}, {"0.1.9", "0.1.10", true}}
	for _, c := range cases {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Errorf("versionLess(%s,%s)=%v", c.a, c.b, got)
		}
	}
}

func TestBackoff(t *testing.T) {
	if backoff(1, 5*time.Minute) != time.Minute || backoff(3, 5*time.Minute) != 4*time.Minute || backoff(10, 5*time.Minute) != 30*time.Minute {
		t.Fatal("backoff schedule")
	}
}

func TestUpdate(t *testing.T) {
	t.Setenv("TALLY_CONFIG_DIR", t.TempDir())
	t.Setenv("TALLY_STATE_DIR", t.TempDir())
	t.Setenv("TALLY_TOKEN", "")
	t.Setenv("TALLY_INSTALL_DIR", "")
	t.Setenv("HOME", t.TempDir()) // no background service to restart

	// Unreachable server: must fail, not "succeed".
	t.Setenv("TALLY_SERVER", "http://127.0.0.1:1")
	if _, errOut, code := run(t, "", "update"); code == 0 || !strings.Contains(errOut, "could not check for updates") {
		t.Fatalf("unreachable server: code=%d stderr=%q", code, errOut)
	}

	// A server that only offers a legacy version.txt + install.sh (or anything
	// unsigned) is never trusted: no script is fetched or run.
	ran := t.TempDir() + "/ran"
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		switch r.URL.Path {
		case "/downloads/version.txt":
			io.WriteString(w, "9.9.9\n")
		case "/install.sh":
			io.WriteString(w, "#!/bin/sh\ntouch '"+ran+"'\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("TALLY_SERVER", srv.URL)
	if _, errOut, code := run(t, "", "update", "--force"); code == 0 || !strings.Contains(errOut, "release.txt") {
		t.Fatalf("unsigned server accepted: code=%d stderr=%q", code, errOut)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a downloaded script was executed")
	}
	for _, h := range hits {
		if h == "/install.sh" {
			t.Fatal("updater fetched install.sh")
		}
	}
}

func TestCheckVerificationURL(t *testing.T) {
	srv := "https://tally.example.com"
	if same, err := checkVerificationURL(srv+"/device?code=ABCD-EFGH", srv); err != nil || !same {
		t.Fatal(same, err)
	}
	// Another https host (e.g. the canonical domain behind an alias): shown, not auto-opened.
	if same, err := checkVerificationURL("https://canonical.example/device", srv); err != nil || same {
		t.Fatal(same, err)
	}
	for _, bad := range []string{"http://tally.example.com/device", "file:///etc/passwd",
		"x-apple.systempreferences:com.apple", "https://tally.example.com@evil.example/", "smb://tally.example.com/share", "javascript:alert(1)"} {
		if _, err := checkVerificationURL(bad, srv); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestUntilNextSlotAlignsMachines(t *testing.T) {
	hour := time.Hour
	base := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	for _, start := range []time.Duration{0, 90 * time.Second, 13 * time.Minute, 59 * time.Minute} {
		now := base.Add(start)
		at := now.Add(untilNextSlot(now, hour))
		lo := base.Add(2 * time.Minute)
		if start > 90*time.Second {
			lo = lo.Add(hour)
		}
		if at.Before(lo) || !at.Before(lo.Add(time.Minute)) {
			t.Errorf("start +%v: next sync at %v, want within a minute of %v", start, at.Format(time.TimeOnly), lo.Format(time.TimeOnly))
		}
	}
	// Short intervals keep the offset and spread inside the interval.
	now := base.Add(17 * time.Second)
	if d := untilNextSlot(now, 5*time.Minute); d < 30*time.Second || d > 6*time.Minute {
		t.Errorf("5m interval: wait %v", d)
	}
}

func TestServerCommand(t *testing.T) {
	t.Setenv("TALLY_CONFIG_DIR", t.TempDir())
	t.Setenv("TALLY_STATE_DIR", t.TempDir())
	t.Setenv("TALLY_SERVER", "")
	t.Setenv("TALLY_TOKEN", "")

	// Nothing set: the build default.
	if out, _, code := run(t, "", "server"); code != 0 || strings.TrimSpace(out) != "http://127.0.0.1:1" {
		t.Fatalf("server = %q (code %d)", out, code)
	}
	// Plain http is only for loopback hosts; nothing is saved for a refused URL.
	if _, _, code := run(t, "", "server", "http://tally.example.com"); code == 0 {
		t.Fatal("plain http to a remote host was accepted")
	}
	if _, _, code := run(t, "", "server", "https://tally.example.com/"); code != 0 {
		t.Fatal("setting the server failed")
	}
	if out, _, _ := run(t, "", "server"); strings.TrimSpace(out) != "https://tally.example.com" {
		t.Fatalf("server after set = %q", out)
	}
	// A linked machine keeps its server until it logs out.
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Token = "tly_test"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	if _, _, code := run(t, "", "server", "https://other.example.com"); code == 0 {
		t.Fatal("a linked machine was moved to another server")
	}
	if _, _, code := run(t, "", "server", "https://tally.example.com"); code != 0 {
		t.Fatal("re-setting the same server on a linked machine failed")
	}
}
