package muse

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const sessionLog = `{"schema_version":1,"record_type":"event","payload_type":"runtime.session","payload_schema_version":1,"id":"e1","recorded_at":1793028000000000,"payload":{"event":{"kind":"model_completed","model":"muse-spark","usage":{"input_tokens":1000,"output_tokens":200,"cache_read_tokens":600,"cached_tokens":600,"reasoning_tokens":50}}}}
{"schema_version":1,"record_type":"event","payload_type":"runtime.session","payload_schema_version":1,"id":"e2","recorded_at":1793028100000000,"payload":{"event":{"kind":"automated_review_completed","model":{"model_id":"muse-review"},"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}}
{"schema_version":1,"record_type":"event","payload_type":"runtime.session","payload_schema_version":1,"id":"e3","recorded_at":1793028100000000,"payload":{"event":{"kind":"resource_usage_sampled","usage":{"input_tokens":1}}}}
not json
`

func TestMuseLogsAndLimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUSE_SESSIONS_DIR", "")
	t.Setenv("MUSE_AUTH_PATH", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := filepath.Join(home, ".local", "share", "muse", "sessions", "2026", "10", "26", "s1")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "session.jsonl"), []byte(sessionLog), 0o644)
	os.MkdirAll(filepath.Join(home, ".config", "muse"), 0o700)
	os.WriteFile(filepath.Join(home, ".config", "muse", "auth.json"), []byte(`{"providers":{"meta":{"mechanism":"oauth","access_token":"dca:abc"}}}`), 0o600)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dca:abc" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"is_subs_active":true,"subs_tier_name":"Muse Code Power","user_email":"me@meta.test","subs_usage":{"window":{"used_percent":12,"resets_at":1793040000},"weekly":{"used_percent":33,"resets_at":1793500000}},"key":"LLM|secret"}`)
	}))
	defer srv.Close()
	keyURL = srv.URL
	env := idekit.TestEnv(home, srv.Client(), "")
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 2 {
		t.Fatalf("events %d", len(res.Events))
	}
	e := res.Events[0]
	if e.DedupeKey != "e1" || e.Tokens.Input != 400 || e.Tokens.CacheRead != 600 || e.Tokens.Output != 150 || e.Tokens.Reasoning != 50 || e.Tokens.Total() != 1200 {
		t.Fatalf("%+v", e)
	}
	if res.Events[1].Model != "muse-review" || res.Events[0].AccountKey == "" {
		t.Fatalf("%+v", res.Events[1])
	}
	if res.Accounts[0].PlanName != "Muse Code Power" || *res.Limits[0].UsedPercent != 12 || *res.Limits[1].UsedPercent != 33 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
}
