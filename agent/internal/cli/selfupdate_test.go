package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/release"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

// releaseServer serves a signed release (manifest + signature + tarball) for this
// platform, signed with a throwaway key the test trusts.
type releaseServer struct {
	*httptest.Server
	priv       ed25519.PrivateKey
	mu         sync.Mutex
	manifest   []byte
	sig        []byte
	tarball    []byte
	downloads  atomic.Int32
	target     string // the "installed binary" the updater replaces
	tamperBody bool
}

func newReleaseServer(t *testing.T, version string) *releaseServer {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKeys := release.PublicKeys
	release.PublicKeys = []string{base64.StdEncoding.EncodeToString(pub)}
	dir := t.TempDir()
	rs := &releaseServer{priv: priv, target: filepath.Join(dir, "tally")}
	if err := os.WriteFile(rs.target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	updateTarget = func() (string, error) { return rs.target, nil }
	targetBlocker = func(string) string { return "" }
	t.Cleanup(func() {
		release.PublicKeys = oldKeys
		updateTarget, targetBlocker = executable, defaultTargetBlocker
	})
	rs.publish(t, version, "binary "+version)
	rs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.mu.Lock()
		defer rs.mu.Unlock()
		switch r.URL.Path {
		case "/downloads/release.txt":
			w.Write(rs.manifest)
		case "/downloads/release.txt.sig":
			w.Write(rs.sig)
		case fmt.Sprintf("/downloads/tally_%s_%s.tar.gz", goruntime.GOOS, goruntime.GOARCH):
			rs.downloads.Add(1)
			w.Write(rs.tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(rs.Close)
	return rs
}

// publish signs a release whose binary is body; the served tarball carries served
// (normally the same bytes).
func (rs *releaseServer) publish(t *testing.T, version, body string) {
	rs.publishServed(t, version, body, body)
}

func (rs *releaseServer) publishServed(t *testing.T, version, signed, served string) {
	t.Helper()
	sum := sha256.Sum256([]byte(signed))
	m, err := release.Format(version, map[string]string{goruntime.GOOS + "_" + goruntime.GOARCH: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	var tb bytes.Buffer
	gz := gzip.NewWriter(&tb)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "THIRD_PARTY_NOTICES.txt", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("hi"))
	_ = tw.WriteHeader(&tar.Header{Name: "tally", Mode: 0o755, Size: int64(len(served)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(served))
	tw.Close()
	gz.Close()
	rs.mu.Lock()
	rs.manifest, rs.sig, rs.tarball = m, []byte(release.Sign(rs.priv, m)), tb.Bytes()
	rs.mu.Unlock()
}

func (rs *releaseServer) installed(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(rs.target)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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
	if code != 0 || !strings.Contains(out, "already up to date") || rs.downloads.Load() != 0 {
		t.Fatalf("same version must not reinstall: code=%d out=%q downloads=%d", code, out, rs.downloads.Load())
	}
	rs.publish(t, "0.1.7", "binary 0.1.7")
	out, _, _ = run(t, "", "update", "--check")
	if !strings.Contains(out, "update available: 0.1.0 → 0.1.7") || rs.downloads.Load() != 0 {
		t.Fatalf("--check: %q", out)
	}
	if out, errOut, code := run(t, "", "update"); code != 0 || rs.installed(t) != "binary 0.1.7" {
		t.Fatalf("newer version should install: %d %s %s", code, out, errOut)
	}
	rs.publish(t, "0.1.0", "binary 0.1.0")
	if _, _, code := run(t, "", "update", "--force"); code != 0 || rs.installed(t) != "binary 0.1.0" {
		t.Fatal("--force should reinstall")
	}
}

// The updater must refuse anything that isn't exactly what the trusted key signed.
func TestUpdateRejectsUnsignedOrTampered(t *testing.T) {
	isolate(t)
	rs := newReleaseServer(t, "0.1.0")
	t.Setenv("TALLY_SERVER", rs.URL)

	// Tarball swapped after signing (compromised origin): binary hash mismatch.
	rs.publishServed(t, "0.2.0", "binary 0.2.0", "evil binary")
	if _, errOut, code := run(t, "", "update"); code == 0 || !strings.Contains(errOut, "does not match the signed release") {
		t.Fatalf("tampered binary installed: code=%d %s", code, errOut)
	}
	if got := rs.installed(t); got != "old binary" {
		t.Fatalf("binary replaced: %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(rs.target))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}

	// Manifest re-signed by someone else's key.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	rs.publish(t, "0.2.0", "binary 0.2.0")
	rs.mu.Lock()
	rs.sig = []byte(release.Sign(other, rs.manifest))
	rs.mu.Unlock()
	if _, errOut, code := run(t, "", "update"); code == 0 || !strings.Contains(errOut, "signature") {
		t.Fatalf("foreign signature accepted: code=%d %s", code, errOut)
	}
	// Manifest edited after signing.
	rs.publish(t, "0.2.0", "binary 0.2.0")
	rs.mu.Lock()
	rs.manifest = bytes.Replace(rs.manifest, []byte("0.2.0"), []byte("0.9.0"), 1)
	rs.mu.Unlock()
	if _, _, code := run(t, "", "update", "--check"); code == 0 {
		t.Fatal("edited manifest accepted")
	}
	if got := rs.installed(t); got != "old binary" {
		t.Fatalf("binary replaced: %q", got)
	}

	// Plain http to a non-loopback server is refused before any request.
	t.Setenv("TALLY_SERVER", "http://example.com")
	if _, errOut, code := run(t, "", "update", "--check"); code == 0 || !strings.Contains(errOut, "plain http") {
		t.Fatalf("http server accepted: %s", errOut)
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
	if !maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed(t) != "binary 0.2.0" {
		t.Fatal("expected an update")
	}
	u := loadUpdateState(st)
	if u.Latest != "0.2.0" || u.UpdatedFrom != "0.1.0" || u.NextCheck.Sub(u.LastCheck) < updateEvery {
		t.Fatalf("state after update: %+v", u)
	}
	// Not due again for a day, even across restarts.
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.downloads.Load() != 1 {
		t.Fatal("checked again before 24h")
	}

	// Install "succeeds" but the binary reports the old version: no restart, and the
	// same release is not retried for a day (no install loop).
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
	n := rs.downloads.Load()
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.downloads.Load() != n {
		t.Fatal("failed release retried within a day")
	}

	// A tampered tarball is never installed by the daemon either.
	reset()
	onDisk = "0.3.0"
	_ = os.WriteFile(rs.target, []byte("old binary"), 0o755)
	rs.publishServed(t, "0.3.0", "binary 0.3.0", "evil binary")
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.installed(t) != "old binary" {
		t.Fatal("daemon installed a tampered binary")
	}
	if u = loadUpdateState(st); !strings.Contains(u.LastError, "does not match") {
		t.Fatalf("tamper not recorded: %+v", u)
	}
	n = rs.downloads.Load()

	// Up to date: nothing to do.
	reset()
	if maybeAutoUpdate(ctx, Build{Version: "0.3.0", DefaultServer: rs.URL}, cfg, st, logger) || rs.downloads.Load() != n {
		t.Fatal("updated although already current")
	}

	// Dev builds / unwritable installs / opt-out never self-update.
	reset()
	blocker = "development build (dev)"
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.downloads.Load() != n {
		t.Fatal("blocked build updated")
	}
	blocker = ""
	reset()
	t.Setenv("TALLY_AUTO_UPDATE", "off")
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.downloads.Load() != n {
		t.Fatal("TALLY_AUTO_UPDATE=off ignored")
	}
	t.Setenv("TALLY_AUTO_UPDATE", "")
	off := false
	cfg.AutoUpdate = &off
	if maybeAutoUpdate(ctx, b, cfg, st, logger) || rs.downloads.Load() != n {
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
