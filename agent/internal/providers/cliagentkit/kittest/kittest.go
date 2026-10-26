// Package kittest provides fixtures for the CLI-agent provider tests.
package kittest

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	_ "modernc.org/sqlite"
)

// Now is the fixed clock used by fixtures.
var Now = time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)

// Env returns an Env rooted at home with a 90-day window.
func Env(t *testing.T, home string) *core.Env {
	t.Helper()
	return &core.Env{
		Home: home, OS: "darwin", HTTP: &http.Client{Timeout: 5 * time.Second},
		Since: Now.AddDate(0, 0, -90), Now: Now, Options: map[string]string{},
		Logf: func(string, ...any) {},
	}
}

// Write creates path (and parents) with content.
func Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// SQL creates a SQLite database at path and executes stmts.
func SQL(t *testing.T, path string, stmts ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
}

// OpenCodeSchema is the subset of the OpenCode/Kilo schema the scanner reads.
var OpenCodeSchema = []string{
	`CREATE TABLE session (id text PRIMARY KEY, directory text NOT NULL)`,
	`CREATE TABLE session_v2 (id text PRIMARY KEY, directory text NOT NULL)`,
	`CREATE TABLE message (id text PRIMARY KEY, session_id text NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)`,
	`CREATE TABLE part (id text PRIMARY KEY, message_id text NOT NULL, session_id text NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)`,
	`CREATE TABLE session_message (id text PRIMARY KEY, session_id text NOT NULL, type text NOT NULL, seq integer, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)`,
	`CREATE TABLE credential (id text PRIMARY KEY, integration_id text, label text NOT NULL, value text NOT NULL, connector_id text, method_id text, active integer, time_created integer NOT NULL, time_updated integer NOT NULL)`,
}

// Ms returns Unix milliseconds for t.
func Ms(t time.Time) int64 { return t.UnixMilli() }

// OpenCodeFixture builds a synthetic OpenCode-family database and returns its path.
// Contents: legacy m1 (2 step-finish parts), legacy m2 (opencode-go, no parts),
// a user message, v2 duplicate of m1, v2-only v1 (openrouter), an idle row.
func OpenCodeFixture(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "opencode.db")
	t0 := Now.Add(-2 * time.Hour)
	ms := Ms(t0)
	stmts := append([]string{}, OpenCodeSchema...)
	stmts = append(stmts,
		`INSERT INTO session VALUES ('s1','/Users/x/projA')`,
		`INSERT INTO session_v2 VALUES ('s2','/Users/x/projB')`,
		fmt.Sprintf(`INSERT INTO message VALUES ('m1','s1',%d,%d,'{"role":"assistant","providerID":"anthropic","modelID":"claude-sonnet-4-5","cost":0,"time":{"created":%d},"path":{"cwd":"/Users/x/projA","root":"/Users/x/projA"},"tokens":{"total":30,"input":10,"output":20,"reasoning":0,"cache":{"read":0,"write":0}}}')`, ms, ms, ms),
		fmt.Sprintf(`INSERT INTO part VALUES ('p1','m1','s1',%d,%d,'{"type":"step-finish","cost":0.5,"tokens":{"total":1150,"input":100,"output":50,"reasoning":0,"cache":{"read":1000,"write":0}}}')`, ms, ms),
		fmt.Sprintf(`INSERT INTO part VALUES ('p2','m1','s1',%d,%d,'{"type":"step-finish","cost":0.25,"tokens":{"total":30,"input":10,"output":20,"reasoning":5,"cache":{"read":0,"write":7}}}')`, ms+1000, ms+1000),
		fmt.Sprintf(`INSERT INTO part VALUES ('p3','m1','s1',%d,%d,'{"type":"text","text":"secret prompt"}')`, ms, ms),
		fmt.Sprintf(`INSERT INTO message VALUES ('m2','s1',%d,%d,'{"role":"assistant","providerID":"opencode-go","modelID":"glm-5","cost":0.01,"time":{"created":%d},"path":{"cwd":"/Users/x/projA"},"tokens":{"input":5,"output":6,"reasoning":0,"cache":{"read":0,"write":0}}}')`, ms, ms, ms),
		fmt.Sprintf(`INSERT INTO message VALUES ('u1','s1',%d,%d,'{"role":"user","time":{"created":%d}}')`, ms, ms, ms),
		fmt.Sprintf(`INSERT INTO session_message VALUES ('m1','s1','assistant',1,%d,%d,'{"model":{"providerID":"anthropic","id":"claude-sonnet-4-5"},"cost":0.75,"tokens":{"input":110,"output":70,"reasoning":5,"cache":{"read":1000,"write":7}},"time":{"created":%d}}')`, ms, ms, ms),
		fmt.Sprintf(`INSERT INTO session_message VALUES ('v1','s2','assistant',2,%d,%d,'{"model":{"providerID":"openrouter","id":"z-ai/glm-5.3-flash"},"cost":0.002,"tokens":{"input":40,"output":4,"reasoning":1,"cache":{"read":0,"write":0}},"time":{"created":%d}}')`, ms, ms, ms+5000),
		fmt.Sprintf(`INSERT INTO session_message VALUES ('i1','s2','idle',3,%d,%d,'{}')`, ms, ms),
		`INSERT INTO credential VALUES ('c1','opencode-go','Go','{"type":"key","key":"go-key-123"}',NULL,NULL,1,1,1)`,
		`INSERT INTO credential VALUES ('c2','opencode','Zen','{"type":"oauth","access":"acc","expires":1}',NULL,NULL,1,1,1)`,
	)
	SQL(t, p, stmts...)
	return p
}
