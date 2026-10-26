package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestCacheHitMissPersist(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "a.jsonl")
	os.WriteFile(log, []byte("one\n"), 0o644)
	cpath := filepath.Join(dir, "cache.gob")

	calls := 0
	parse := func() ([]core.UsageEvent, error) {
		calls++
		return []core.UsageEvent{{Provider: "claude", Model: "m", Time: time.Unix(1_700_000_000, 0).UTC(), Tokens: core.Tokens{Input: int64(calls)}, DedupeKey: "k"}}, nil
	}
	c := Open(cpath, "v1")
	fc := c.For("claude")
	ev, _ := fc.Events(log, parse)
	ev2, _ := fc.Events(log, parse)
	if calls != 1 || len(ev) != 1 || ev2[0].Tokens.Input != 1 {
		t.Fatalf("expected one parse, got %d", calls)
	}
	// Another provider reading the same path must not share the entry.
	c.For("other").Events(log, parse)
	if calls != 2 {
		t.Fatalf("provider scoping broken: %d", calls)
	}
	// Callers mutating results must not corrupt the cache.
	ev2[0].Model = "mutated"
	if again, _ := fc.Events(log, parse); again[0].Model != "m" {
		t.Fatal("cache entry was mutated by caller")
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	// Reload: still a hit.
	c2 := Open(cpath, "v1")
	if _, err := c2.For("claude").Events(log, parse); err != nil || calls != 2 {
		t.Fatalf("persisted hit expected, calls=%d", calls)
	}
	// File grows → re-parse.
	os.WriteFile(log, []byte("one\ntwo\n"), 0o644)
	c2.For("claude").Events(log, parse)
	if calls != 3 {
		t.Fatalf("changed file should re-parse, calls=%d", calls)
	}
	// Different agent version → cache discarded.
	c3 := Open(cpath, "v2")
	if c3.Len() != 0 {
		t.Fatalf("version change should discard cache, len=%d", c3.Len())
	}
}

func TestMissingFileFallsThrough(t *testing.T) {
	c := Open(filepath.Join(t.TempDir(), "c.gob"), "v")
	n := 0
	c.For("p").Events("/nonexistent/file", func() ([]core.UsageEvent, error) { n++; return nil, nil })
	c.For("p").Events("/nonexistent/file", func() ([]core.UsageEvent, error) { n++; return nil, nil })
	if n != 2 || c.Len() != 0 {
		t.Fatalf("missing file should not be cached: n=%d len=%d", n, c.Len())
	}
}
