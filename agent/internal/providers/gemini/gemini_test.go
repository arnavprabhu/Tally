package gemini

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const chatJSON = `{"sessionId":"s1","projectHash":"abc","startTime":"2026-10-26T12:00:00Z","messages":[
 {"id":"m0","timestamp":"2026-10-26T12:00:00Z","type":"user","content":"secret prompt"},
 {"id":"m1","timestamp":"2026-10-26T12:00:05Z","type":"gemini","content":"answer","model":"gemini-2.5-pro","tokens":{"input":1000,"output":200,"cached":400,"thoughts":50,"tool":10,"total":1260}},
 {"id":"m2","timestamp":"2026-10-26T12:01:00Z","type":"gemini","model":"gemini-2.5-flash","tokens":{"input":10,"output":5,"cached":0,"thoughts":0,"tool":0,"total":15}}
]}`

const chatJSONL = `{"sessionId":"s2","projectHash":"abc","startTime":"2026-10-26T12:00:00Z","kind":"main"}
{"id":"m1","timestamp":"2026-10-26T13:00:00Z","type":"user","content":"hi"}
{"id":"m2","timestamp":"2026-10-26T13:00:01Z","type":"gemini","model":"gemini-3-pro","tokens":{"input":30,"output":3,"cached":10,"thoughts":2,"total":35}}
`

func TestParseChat(t *testing.T) {
	evs := parseChat([]byte(chatJSON), "tally")
	if len(evs) != 2 {
		t.Fatalf("events %d", len(evs))
	}
	e := evs[0]
	if e.Tokens.Input != 610 || e.Tokens.CacheRead != 400 || e.Tokens.Output != 200 || e.Tokens.Reasoning != 50 ||
		e.Model != "gemini-2.5-pro" || e.Project != "tally" || e.DedupeKey != "gemini:s1:m1" {
		t.Errorf("e %+v", e)
	}
	evs = parseChat([]byte(chatJSONL), "")
	if len(evs) != 1 || evs[0].Tokens.Input != 20 || evs[0].DedupeKey != "gemini:s2:m2" {
		t.Errorf("jsonl %+v", evs)
	}
}

func TestCollectLogsProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", "")
	proj := filepath.Join(home, ".gemini", "tmp", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	kittest.Write(t, filepath.Join(proj, ".project_root"), "/Users/x/code/myrepo\n")
	kittest.Write(t, filepath.Join(proj, "chats", "session-2026-10-26T12-00-abc.json"), chatJSON)
	env := kittest.Env(t, home)
	if !(provider{}).Detect(env) {
		t.Fatal("not detected")
	}
	res, err := provider{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 2 || res.Events[0].Project != "myrepo" {
		t.Fatalf("events %+v", res.Events)
	}
}

func fakeJWT(claims string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(claims)) + ".sig"
}

func TestFetchQuota(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".gemini")
	kittest.Write(t, filepath.Join(dir, "settings.json"), `{"security":{"auth":{"selectedType":"oauth-personal"}}}`)
	exp := kittest.Now.Add(time.Hour).UnixMilli()
	kittest.Write(t, filepath.Join(dir, "oauth_creds.json"), fmt.Sprintf(`{"access_token":"ya29.tok","refresh_token":"r","id_token":%q,"expiry_date":%d}`, fakeJWT(`{"email":"me@example.com"}`), exp))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ya29.tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/ca":
			_, _ = w.Write([]byte(`{"currentTier":{"id":"standard-tier"},"paidTier":{"name":"Google AI Pro"},"cloudaicompanionProject":"proj-1"}`))
		case "/quota":
			_, _ = w.Write([]byte(`{"buckets":[
				{"modelId":"gemini-2.5-pro","remainingFraction":0.8,"resetTime":"2026-10-27T00:00:00Z","tokenType":"REQUESTS"},
				{"modelId":"gemini-2.5-pro","remainingFraction":0.6,"resetTime":"2026-10-27T00:00:00Z","tokenType":"INPUT_TOKENS"},
				{"modelId":"gemini-2.5-flash","remainingFraction":1.0},
				{"modelId":"gemini-2.5-flash-lite","remainingFraction":0.25}]}`))
		}
	}))
	defer srv.Close()
	env := kittest.Env(t, home)
	acct, limits, err := fetchQuota(context.Background(), env, dir, endpoints{codeAssist: srv.URL + "/ca", quota: srv.URL + "/quota"})
	if err != nil {
		t.Fatal(err)
	}
	if acct == nil || acct.Label != "me@example.com" || acct.PlanName != "Google AI Pro" || acct.AccountKey == "" {
		t.Errorf("acct %+v", acct)
	}
	got := map[string]float64{}
	for _, l := range limits {
		got[l.Window] = *l.UsedPercent
	}
	if len(got) != 3 || int(got["daily_pro"]) != 40 || got["daily_flash"] != 0 || got["daily_flash_lite"] != 75 {
		t.Errorf("limits %v", got)
	}
}

func TestExpiredTokenSkipped(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".gemini")
	kittest.Write(t, filepath.Join(dir, "oauth_creds.json"), fmt.Sprintf(`{"access_token":"old","id_token":%q,"expiry_date":1000}`, fakeJWT(`{"email":"me@example.com"}`)))
	acct, limits, err := fetchQuota(context.Background(), kittest.Env(t, home), dir, endpoints{codeAssist: "http://127.0.0.1:1/x", quota: "http://127.0.0.1:1/y"})
	if err != nil || len(limits) != 0 || acct != nil {
		t.Errorf("expired: %v %v %v", acct, limits, err)
	}
}
