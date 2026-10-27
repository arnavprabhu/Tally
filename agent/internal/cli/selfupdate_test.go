package cli

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

// releaseServer serves version.txt and an install.sh that records it ran.
type releaseServer struct {
	*httptest.Server
	version   atomic.Value // string
	installed atomic.Int32
	marker    string
}

func newReleaseServer(t *testing.T, version string) *releaseServer {
	t.Helper()
	rs := &releaseServer{marker: filepath.Join(t.TempDir(), "ran")}
	rs.version.Store(version)
	rs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downloads/version.txt":
			io.WriteString(w, rs.version.Load().(string)+"\n")
		case "/install.sh":
			rs.installed.Add(1)
			io.WriteString(w, "#!/bin/sh\nprintf '%s %s' \"$TALLY_SKIP_SERVICE\" \"$TALLY_INSTALL_DIR\" > '"+rs.marker+"'\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(rs.Close)
	return rs
}

func isolate(t *testing.T) *state.Store {
	t.Helper()
	t.Setenv("TALLY_CONFIG_DIR", t.TempDir())
	t.Setenv("TALLY_STATE_DIR", t.TempDir())
	t.Setenv("TALLY_TOKEN", "")
	t.Setenv("TALLY_INSTALL_DIR", "")
	t.Setenv("TALLY_AUTO_UPDATE", "")
	t.Setenv("HOME", t.TempDir()) // no real background service to restart
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestUpdateCheckAndUpToDate(t *testing.T) {
	isolate(t)
	rs := newReleaseServer(t, "0.1.0") // run() builds as 0.1.0
	t.Setenv("TALLY_SERVER", rs.URL)

	out, _, code := run(t, "", "update")
	if code != 0 || !strings.Contains(out, "already up to date") || rs.installed.Load() != 0 {
		t.Fatalf("same version must not reinstall: code=%d out=%q installs=%d", code, out, rs.installed.Load())
	}
	rs.version.Store("0.1.7")
	out, _, _ = run(t, "", "update", "--check")
	if !strings.Contains(out, "update available: 0.1.0 → 0.1.7") || rs.installed.Load() != 0 {
		t.Fatalf("--check: %q", out)
	}
	if _, errOut, code := run(t, "", "update"); code != 0 || rs.installed.Load() != 1 {
		t.Fatalf("newer version should install: %d %s", code, errOut)
	}
	// The installer is told not to touch the service; update restarts it itself.
	if got, _ := os.ReadFile(rs.marker); !strings.HasPrefix(string(got), "1 ") {
		t.Fatalf("installer env = %q, want TALLY_SKIP_SERVICE=1", got)
	}
	rs.version.Store("0.1.0")
	if _, _, code := run(t, "", "update", "--force"); code != 0 || rs.installed.Load() != 2 {
		t.Fatal("--force should reinstall")
	}
}

func TestAutoUpdate(t *testing.T) {
	st := isolate(t)
	rs := newReleaseServer(t, "0.2.0")
	t.Setenv("TALLY_SERVER", rs.URL)
	cfg, _ := config.Load()
	b := Build{Version: "0.1.0", DefaultServer: rs.URL}
	logger := log.New(io.Discard, "", 0)

	blocker, onDisk := "", "0.2.0"
	selfUpdateBlocker = func(Build) string { return blocker }
	installedVersion = func() string { return onDisk }
	t.Cleanup(func() { selfUpdateBlocker, installedVersion = defaultSelfUpdateBlocker, defaultInstalledVersion })
	ctx := context.Background()
	reset := func() { _ = os.Remove(st.Path(updateStateFile)) }

	// Newer release: installs and asks the daemon to restart.
	if !maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != 1 {
		t.Fatal("expected an update")
	}
	u := loadUpdateState(st)
	if u.Latest != "0.2.0" || u.UpdatedFrom != "0.1.0" || u.NextCheck.Sub(u.LastCheck) < updateEvery {
		t.Fatalf("state after update: %+v", u)
	}
	// Not due again for a day, even across restarts.
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != 1 {
		t.Fatal("checked again before 24h")
	}

	// Installer "succeeds" but the binary didn't change: no restart, and the same
	// release is not retried for a day (no install loop).
	reset()
	onDisk = "0.1.0"
	if maybeAutoUpdate(ctx, b, cfg, st, logger) {
		t.Fatal("restart requested although the binary is unchanged")
	}
	u = loadUpdateState(st)
	if u.FailedVersion != "0.2.0" || !strings.Contains(u.LastError, "expected 0.2.0") {
		t.Fatalf("failure not recorded: %+v", u)
	}
	u.NextCheck = time.Time{}
	_ = st.WriteJSON(updateStateFile, u)
	n := rs.installed.Load()
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != n {
		t.Fatal("failed release retried within a day")
	}

	// Up to date: nothing to do.
	reset()
	if maybeAutoUpdate(ctx, Build{Version: "0.2.0", DefaultServer: rs.URL}, cfg, st, logger) || rs.installed.Load() != n {
		t.Fatal("updated although already current")
	}

	// Dev builds / unwritable installs / opt-out never self-update.
	reset()
	blocker = "development build (dev)"
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != n {
		t.Fatal("blocked build updated")
	}
	blocker = ""
	reset()
	t.Setenv("TALLY_AUTO_UPDATE", "off")
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != n {
		t.Fatal("TALLY_AUTO_UPDATE=off ignored")
	}
	t.Setenv("TALLY_AUTO_UPDATE", "")
	off := false
	cfg.AutoUpdate = &off
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed.Load() != n {
		t.Fatal("auto_update=false ignored")
	}
	cfg.AutoUpdate = nil

	// Offline: retry within the hour, not tomorrow.
	reset()
	rs.Close()
	before := time.Now()
	if maybeAutoUpdate(ctx, b, cfg, st, logger) {
		t.Fatal("updated while offline")
	}
	if u = loadUpdateState(st); u.NextCheck.After(before.Add(time.Hour+time.Minute)) || u.LastError == "" {
		t.Fatalf("offline retry schedule: %+v", u)
	}
}

func TestDefaultBlocker(t *testing.T) {
	if defaultSelfUpdateBlocker(Build{Version: "dev"}) == "" {
		t.Fatal("dev build must not self-update")
	}
	// The test binary lives in a go-build temp dir.
	if defaultSelfUpdateBlocker(Build{Version: "1.2.3"}) == "" {
		t.Fatal("go-build binary must not self-update")
	}
}

func TestDaemonLock(t *testing.T) {
	st := isolate(t)
	l, err := acquireDaemonLock(context.Background(), st, log.New(io.Discard, "", 0), true)
	if err != nil {
		t.Fatal(err)
	}
	if pid := daemonPID(st); pid != os.Getpid() {
		t.Fatalf("daemonPID = %d, want %d", pid, os.Getpid())
	}
	if _, err := acquireDaemonLock(context.Background(), st, log.New(io.Discard, "", 0), true); err == nil || !strings.Contains(err.Error(), "already") && !strings.Contains(err.Error(), "another tally daemon") {
		t.Fatalf("second daemon got the lock: %v", err)
	}
	// A waiting (non --once) daemon gives up cleanly on shutdown.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := acquireDaemonLock(ctx, st, log.New(io.Discard, "", 0), false); err == nil {
		t.Fatal("expected context error while waiting")
	}
	l.release()
	if pid := daemonPID(st); pid != 0 {
		t.Fatalf("lock still held by %d", pid)
	}
}

// A fresh `tally login` must wake an idle daemon within seconds, not after its interval.
func TestSleepWakesOnConfigChange(t *testing.T) {
	isolate(t)
	cfg, _ := config.Load()
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(1200 * time.Millisecond)
		c, _ := config.Load()
		c.Token = "tly_x"
		_ = c.Save()
	}()
	start := time.Now()
	if !sleepUntilConfigChange(context.Background(), configStamp(), time.Minute) {
		t.Fatal("did not wake on config change")
	}
	if waited := time.Since(start); waited > configPollEvery+2*time.Second {
		t.Fatalf("woke after %v", waited)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if sleepUntilConfigChange(ctx, configStamp(), time.Minute) {
		t.Fatal("cancelled sleep reported a change")
	}
	// A change that landed while the daemon was busy syncing wakes it right away.
	before := configStamp()
	time.Sleep(10 * time.Millisecond)
	c, _ := config.Load()
	c.UserEmail = "x@y.z"
	_ = c.Save()
	if !sleepUntilConfigChange(context.Background(), before, time.Minute) {
		t.Fatal("missed a change made before the sleep started")
	}
}

// Before login the daemon idles instead of failing; it exits cleanly in --once mode.
func TestDaemonIdleBeforeLogin(t *testing.T) {
	st := isolate(t)
	t.Setenv("TALLY_SERVER", "http://127.0.0.1:1")
	var errb strings.Builder
	old := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	_, _, code := run(t, "", "daemon", "--once")
	w.Close()
	os.Stderr = old
	b, _ := io.ReadAll(r)
	errb.Write(b)
	if code != 0 || !strings.Contains(errb.String(), "not logged in") {
		t.Fatalf("daemon --once before login: code=%d log=%q", code, errb.String())
	}
	if daemonPID(st) != 0 {
		t.Fatal("daemon lock leaked")
	}
}
