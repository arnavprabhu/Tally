package service

import (
	"os"
	"path/filepath"
	"testing"
)

// agent.log holds provider/project names and errors: it must be 0600 even when an
// older install (or launchd/cron/systemd creating it under umask 022) left it 0644.
func TestStartDetachedTightensLogMode(t *testing.T) {
	exe := "/usr/bin/true"
	if _, err := os.Stat(exe); err != nil {
		t.Skip("no /usr/bin/true")
	}
	dir := t.TempDir()
	s := Spec{Executable: exe, StateDir: dir}
	if err := os.WriteFile(s.logPath(), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.logPath(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := startDetached(s); err != nil {
		t.Fatal(err)
	}
	assertMode(t, s.logPath(), 0o600)
}

func assertMode(t *testing.T, p string, want os.FileMode) {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", filepath.Base(p), got, want)
	}
}

func TestEnsureLogFile(t *testing.T) {
	dir := t.TempDir()
	fresh := filepath.Join(dir, "agent.log")
	if err := EnsureLogFile(fresh); err != nil {
		t.Fatal(err)
	}
	assertMode(t, fresh, 0o600)

	old := filepath.Join(dir, "old.log")
	if err := os.WriteFile(old, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(old, 0o644)
	if err := EnsureLogFile(old); err != nil {
		t.Fatal(err)
	}
	assertMode(t, old, 0o600)
	if b, _ := os.ReadFile(old); string(b) != "keep\n" {
		t.Fatalf("existing log content must be kept, got %q", b)
	}
}
