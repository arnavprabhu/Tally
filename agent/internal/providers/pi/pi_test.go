package pi

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const session = `{"type":"session","version":3,"id":"sess-1","timestamp":"2026-10-26T13:00:00.000Z","cwd":"/Users/x/work/tally"}
{"type":"model_change","id":"mc1","provider":"anthropic","modelId":"claude-sonnet-4-5","timestamp":"2026-10-26T13:00:01.000Z"}
{"type":"message","id":"u1","message":{"role":"user","content":"do the secret thing"},"timestamp":"2026-10-26T13:00:02.000Z"}
{"type":"message","id":"a1","message":{"role":"assistant","provider":"anthropic","model":"claude-sonnet-4-5","usage":{"input":100,"output":50,"cacheRead":1000,"cacheWrite":200,"totalTokens":1350,"cost":{"total":0.0123}},"timestamp":1793019603000},"timestamp":"2026-10-26T13:00:03.000Z"}
{"type":"message","id":"a2","message":{"role":"assistant","usage":{"input":10,"output":20,"reasoning":5,"cacheRead":0,"cacheWrite":0,"totalTokens":30}},"timestamp":"2026-10-26T13:05:00.000Z"}
{"type":"message","id":"a3","message":{"role":"assistant","usage":{"input":10,"output":20,"reasoning":5,"totalTokens":35}},"timestamp":"2026-10-26T13:06:00.000Z"}
not json
`

func TestParse(t *testing.T) {
	evs, err := parse(strings.NewReader(session), "file")
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 3 {
		t.Fatalf("events %d", len(evs))
	}
	a1 := evs[0]
	if a1.Tokens.Input != 100 || a1.Tokens.CacheRead != 1000 || a1.Tokens.CacheWrite != 200 || a1.CostUSD != 0.0123 ||
		a1.Project != "tally" || a1.DedupeKey != "pi:sess-1:a1" || a1.Model != "claude-sonnet-4-5" {
		t.Errorf("a1 %+v", a1)
	}
	// reasoning included in output (total == input+output) → split
	if a2 := evs[1]; a2.Tokens.Output != 15 || a2.Tokens.Reasoning != 5 || a2.Model != "claude-sonnet-4-5" {
		t.Errorf("a2 %+v", a2)
	}
	// reasoning reported separately (total == input+output+reasoning)
	if a3 := evs[2]; a3.Tokens.Output != 20 || a3.Tokens.Reasoning != 5 {
		t.Errorf("a3 %+v", a3)
	}
}

func TestCollectDedupesAcrossRoots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	kittest.Write(t, filepath.Join(home, ".pi", "agent", "sessions", "--Users-x--", "s.jsonl"), session)
	kittest.Write(t, filepath.Join(home, ".omp", "agent", "sessions", "copy", "s.jsonl"), session)
	env := kittest.Env(t, home)
	p := provider{}
	if !p.Detect(env) {
		t.Fatal("not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 3 {
		t.Fatalf("events %d (dedupe failed?)", len(res.Events))
	}
}
