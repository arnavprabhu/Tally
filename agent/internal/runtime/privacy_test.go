package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

// pathLeakHome turns on the zzpaths provider (only for TestLogsNeverContainFullPaths).
var pathLeakHome string

func init() {
	core.Register(&fakeProv{id: "zzpaths", kinds: []core.Kind{core.KindLocalLogs}, on: true,
		detect: func(*core.Env) bool { return pathLeakHome != "" },
		collect: func(_ context.Context, env *core.Env) (*core.Result, error) {
			p := filepath.Join(env.Home, "clients", "acme-secret", "sess-1", "updates.jsonl")
			// The shapes providers actually log: a path arg, and an *os.PathError.
			env.Logf("%s: %v", p, fmt.Errorf("bad line"))
			_, err := os.ReadFile(filepath.Join(env.Home, "clients", "acme-secret", "quota.json"))
			env.Logf("read quota file: %v", err)
			return nil, fmt.Errorf("read quota file: %w", err)
		}})
}

// SPEC: never log paths beyond the project basename. Provider log lines and provider
// errors land in agent.log / last_sync.json / providers.json, so the runtime strips
// directories from user file paths at that boundary.
func TestLogsNeverContainFullPaths(t *testing.T) {
	home := t.TempDir()
	pathLeakHome = home
	defer func() { pathLeakHome = "" }()
	t.Setenv("TALLY_SERVER", "")
	t.Setenv("TALLY_TOKEN", "")

	cfg, _ := config.LoadFrom(filepath.Join(t.TempDir(), "config.json"))
	st, _ := state.New(t.TempDir())
	var mu sync.Mutex
	var lines []string
	rt := &Runtime{Cfg: cfg, Store: st, Version: "0.1.0", Server: "http://127.0.0.1:1", Home: home,
		Now: func() time.Time { return fakeNow },
		Logf: func(f string, a ...any) {
			mu.Lock()
			lines = append(lines, fmt.Sprintf(f, a...))
			mu.Unlock()
		}}
	res, err := rt.Sync(context.Background(), SyncOptions{DryRun: true, Providers: []string{"zzpaths"}})
	if err != nil {
		t.Fatal(err)
	}
	var perr string
	for _, p := range res.Summary.Providers {
		if p.ID == "zzpaths" {
			perr = p.Error
		}
	}
	all := strings.Join(lines, "\n") + "\n" + perr
	if provs, _ := st.LoadProviders(); provs["zzpaths"] != nil {
		all += "\n" + provs["zzpaths"].LastError
	}
	if strings.Contains(all, "acme-secret") || strings.Contains(all, home) {
		t.Fatalf("full path leaked:\n%s", all)
	}
	for _, want := range []string{"updates.jsonl", "quota.json"} {
		if !strings.Contains(all, want) {
			t.Fatalf("basename %q should be kept:\n%s", want, all)
		}
	}
}
