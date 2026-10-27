package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The daemon re-checks agent.log every iteration: a 0644 file left by an older
// install or created by launchd/cron under umask 022 is tightened to 0600.
func TestRotateLogTightensMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.log")
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(p, 0o644)
	rotateLog(p)
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Fatalf("agent.log mode = %o, want 600", got)
	}
}
