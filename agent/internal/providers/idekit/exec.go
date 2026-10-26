package idekit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// FindBinary resolves a CLI from an explicit override env var, PATH, then the
// common install dirs. Returns "" when not found.
func FindBinary(home, name, overrideEnv string) string {
	if overrideEnv != "" {
		if v, ok := os.LookupEnv(overrideEnv); ok {
			v = strings.TrimSpace(v)
			if v != "" && isExec(v) {
				return v
			}
			return "" // explicit override is authoritative
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"),
		filepath.Join(home, ".volta", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
	} {
		p := filepath.Join(dir, name)
		if isExec(p) {
			return p
		}
	}
	return ""
}

func isExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// RunCommand runs a binary with a hard timeout and returns stdout (stderr is
// discarded so CLI diagnostics never leak into logs). extraEnv entries are KEY=VALUE.
func RunCommand(ctx context.Context, timeout time.Duration, bin string, args []string, extraEnv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	env := os.Environ()
	// Make sure node-based CLIs find their runtime even from launchd.
	path := os.Getenv("PATH")
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if !strings.Contains(path, d) {
			path += string(os.PathListSeparator) + d
		}
	}
	env = append(env, "PATH="+path, "NO_COLOR=1", "CI=1")
	env = append(env, extraEnv...)
	cmd.Env = env
	cmd.Stdin = nil
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("%s timed out after %s", filepath.Base(bin), timeout)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return out.String(), fmt.Errorf("%s exited with status %d", filepath.Base(bin), ee.ExitCode())
		}
		return out.String(), err
	}
	return out.String(), nil
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

// StripANSI removes terminal escape sequences.
func StripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }
