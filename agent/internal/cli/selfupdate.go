package cli

// Self-update. Releases publish a signed manifest (<server>/downloads/release.txt +
// release.txt.sig, see internal/release) next to the tarballs. `tally update` and the
// daemon's daily check verify the manifest's signature against the key compiled into
// this binary, then download this platform's tarball, check the extracted binary's
// sha256 against the manifest and swap it in place. No downloaded script is ever run,
// and nothing the server says is trusted unless it is signed.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/release"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/service"
	"github.com/arnavprabhu/tally/agent/internal/state"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

const (
	updateEvery     = 24 * time.Hour
	updateJitter    = time.Hour // spread a fleet's checks
	updateStateFile = "update.json"
	maxBinarySize   = 512 << 20
)

var releaseVersionRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// updateState is persisted so restarts don't re-check, and a release that fails to
// install isn't retried in a tight loop.
type updateState struct {
	LastCheck     time.Time `json:"last_check"`
	NextCheck     time.Time `json:"next_check"`
	Latest        string    `json:"latest,omitempty"`
	FailedVersion string    `json:"failed_version,omitempty"`
	FailedAt      time.Time `json:"failed_at,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	UpdatedFrom   string    `json:"updated_from,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

func loadUpdateState(st *state.Store) updateState {
	var u updateState
	_ = st.ReadJSON(updateStateFile, &u)
	return u
}

var updateHTTP = &http.Client{CheckRedirect: upload.SameOriginRedirect}

func httpOpen(ctx context.Context, url, ua string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

func httpGet(ctx context.Context, url, ua string, limit int64) ([]byte, error) {
	resp, err := httpOpen(ctx, url, ua)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// latestRelease downloads the release manifest and verifies its signature. Nothing
// in it is used unless the signature checks out.
func latestRelease(ctx context.Context, b Build, server string) (*release.Manifest, error) {
	if err := config.CheckServerURL(server); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ua := runtime.UserAgent(b.Version)
	manifest, err := httpGet(ctx, server+"/downloads/release.txt", ua, 64<<10)
	if err != nil {
		return nil, err
	}
	sig, err := httpGet(ctx, server+"/downloads/release.txt.sig", ua, 1<<10)
	if err != nil {
		return nil, err
	}
	m, err := release.Verify(manifest, sig)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", server, err)
	}
	return m, nil
}

// executable is the running binary with symlinks resolved.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe, nil
}

// Test seams.
var (
	selfUpdateBlocker = defaultSelfUpdateBlocker
	installedVersion  = defaultInstalledVersion
	updateTarget      = executable
	targetBlocker     = defaultTargetBlocker
)

// defaultSelfUpdateBlocker explains why this binary must not replace itself ("" = ok).
func defaultSelfUpdateBlocker(b Build) string {
	if b.Version == "" || b.Version == "dev" || !releaseVersionRE.MatchString(b.Version) {
		return "development build (" + b.Version + ")"
	}
	exe, err := updateTarget()
	if err != nil {
		return "cannot locate the running binary"
	}
	return targetBlocker(exe)
}

// defaultTargetBlocker explains why exe must not be replaced in place ("" = ok).
func defaultTargetBlocker(exe string) string {
	for _, managed := range []string{"/Cellar/", "/nix/store/", "go-build"} {
		if strings.Contains(exe, managed) {
			return "managed install (" + exe + ")"
		}
	}
	if strings.HasPrefix(exe, os.TempDir()) {
		return "temporary binary (" + exe + ")"
	}
	// The new binary is written next to the old one and renamed over it.
	f, err := os.CreateTemp(filepath.Dir(exe), ".tally-write-test-*")
	if err != nil {
		return filepath.Dir(exe) + " is not writable"
	}
	f.Close()
	os.Remove(f.Name())
	return ""
}

// installRelease downloads this platform's tarball, extracts the tally binary next to
// exe, checks its sha256 against the signed manifest and atomically replaces exe.
func installRelease(ctx context.Context, b Build, server string, m *release.Manifest, exe string) error {
	want, err := m.Binary(goruntime.GOOS, goruntime.GOARCH)
	if err != nil {
		return err
	}
	if err := config.CheckServerURL(server); err != nil {
		return err
	}
	url := fmt.Sprintf("%s/downloads/tally_%s_%s.tar.gz", server, goruntime.GOOS, goruntime.GOARCH)
	resp, err := httpOpen(ctx, url, runtime.UserAgent(b.Version))
	if err != nil {
		return fmt.Errorf("could not download the release: %w", err)
	}
	defer resp.Body.Close()
	gz, err := gzip.NewReader(io.LimitReader(resp.Body, maxBinarySize))
	if err != nil {
		return fmt.Errorf("%s is not a gzip archive: %w", url, err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("%s does not contain a tally binary", url)
		}
		if err != nil {
			return fmt.Errorf("reading %s: %w", url, err)
		}
		if hdr.Typeflag != tar.TypeReg || strings.TrimPrefix(hdr.Name, "./") != "tally" {
			continue
		}
		if hdr.Size <= 0 || hdr.Size > maxBinarySize {
			return fmt.Errorf("tally binary in %s has an implausible size (%d)", url, hdr.Size)
		}
		return replaceBinary(exe, io.LimitReader(tr, hdr.Size), want, m.Version)
	}
}

func replaceBinary(exe string, r io.Reader, want []byte, version string) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".tally-update-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), r); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o755); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := h.Sum(nil); !bytes.Equal(got, want) {
		return fmt.Errorf("downloaded binary does not match the signed release %s (sha256 %x, expected %x); not installing", version, got, want)
	}
	return os.Rename(tmp, exe)
}

// defaultInstalledVersion asks the binary on disk (possibly just replaced) for its version.
func defaultInstalledVersion() string {
	exe, err := updateTarget()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").Output()
	if err != nil {
		return ""
	}
	// "tally 0.2.3 (darwin/arm64) pricing …"
	if f := strings.Fields(string(out)); len(f) >= 2 && f[0] == "tally" {
		return f[1]
	}
	return ""
}

// serviceSpec describes the background service for the running binary. The service
// doesn't see the login shell, so it gets this shell's PATH and tally overrides.
func serviceSpec() (service.Spec, error) {
	exe, err := executable()
	if err != nil {
		return service.Spec{}, err
	}
	env := map[string]string{}
	if p := os.Getenv("PATH"); p != "" {
		env["PATH"] = p
	}
	for _, k := range []string{"TALLY_CONFIG_DIR", "TALLY_STATE_DIR", "TALLY_SERVER", "TALLY_AUTO_UPDATE", "XDG_CONFIG_HOME", "XDG_STATE_HOME"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	return service.Spec{Executable: exe, StateDir: config.StateDir(), Home: homeDir(), Env: env}, nil
}

/* ───────── tally update ───────── */

func cmdUpdate(b Build, args []string) error {
	fs := newFlags("update")
	force := fs.Bool("force", false, "reinstall even if this is the latest version")
	check := fs.Bool("check", false, "only report whether an update is available")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	server := cfg.ServerURL(b.DefaultServer)
	ctx, cancel := signalContext()
	defer cancel()

	m, err := latestRelease(ctx, b, server)
	if err != nil {
		return fmt.Errorf("could not check for updates: %w", err)
	}
	latest := m.Version
	switch {
	case *check:
		if versionLess(b.Version, latest) {
			fmt.Fprintf(stdout, "update available: %s → %s (run `tally update`)\n", b.Version, latest)
		} else {
			fmt.Fprintf(stdout, "up to date (%s, latest %s)\n", b.Version, latest)
		}
		return nil
	case !*force && b.Version == latest:
		fmt.Fprintf(stdout, "already up to date (%s). Use --force to reinstall.\n", b.Version)
		return nil
	case !*force && versionLess(latest, b.Version):
		fmt.Fprintf(stdout, "this build (%s) is newer than the published release (%s); nothing to do.\n", b.Version, latest)
		return nil
	}

	exe, err := updateTarget()
	if err != nil {
		return fmt.Errorf("cannot locate the running binary: %w", err)
	}
	if why := targetBlocker(exe); why != "" {
		return fmt.Errorf("cannot update in place: %s — reinstall with %s/install.sh or your package manager", why, server)
	}
	fmt.Fprintf(stdout, "downloading tally %s for %s/%s from %s\n", latest, goruntime.GOOS, goruntime.GOARCH, server)
	ictx, icancel := context.WithTimeout(ctx, 10*time.Minute)
	err = installRelease(ictx, b, server, m, exe)
	icancel()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed %s (tally %s, signature and sha256 verified)\n", exe, latest)
	if st, err := openStore(); err == nil {
		u := loadUpdateState(st)
		u.LastCheck, u.Latest, u.FailedVersion, u.LastError = time.Now(), latest, "", ""
		u.NextCheck = u.LastCheck.Add(updateEvery)
		_ = st.WriteJSON(updateStateFile, u)
	}
	if service.GetStatus(homeDir(), config.StateDir()).Installed {
		spec, _ := serviceSpec()
		if err := service.Restart(spec); err != nil {
			fmt.Fprintf(stderr, "could not restart the service: %v\n", err)
		} else {
			fmt.Fprintln(stdout, "restarted the background service")
		}
	}
	return nil
}

/* ───────── daemon auto-update ───────── */

// autoUpdateDue reports whether the daemon should check now.
func autoUpdateDue(u updateState, now time.Time) bool {
	return u.NextCheck.IsZero() || !now.Before(u.NextCheck)
}

// maybeAutoUpdate runs the daily check. It returns true when a newer binary was
// installed in place and the daemon should restart into it.
func maybeAutoUpdate(ctx context.Context, b Build, cfg *config.Config, st *state.Store, logger *log.Logger) bool {
	if cfg == nil || !cfg.AutoUpdateEnabled() {
		return false
	}
	u := loadUpdateState(st)
	now := time.Now()
	if !autoUpdateDue(u, now) {
		return false
	}
	u.LastCheck = now
	u.NextCheck = now.Add(updateEvery + time.Duration(rand.Int64N(int64(updateJitter))))
	save := func() { _ = st.WriteJSON(updateStateFile, u) }
	defer save()

	if why := selfUpdateBlocker(b); why != "" {
		u.LastError = "auto-update off: " + why
		return false
	}
	server := cfg.ServerURL(b.DefaultServer)
	m, err := latestRelease(ctx, b, server)
	if err != nil {
		u.LastError = err.Error()
		// Offline or server hiccup: try again in an hour rather than a day.
		u.NextCheck = now.Add(time.Hour)
		logger.Printf("update check failed: %v", err)
		return false
	}
	latest := m.Version
	u.Latest, u.LastError = latest, ""
	if !versionLess(b.Version, latest) {
		return false
	}
	if u.FailedVersion == latest && now.Sub(u.FailedAt) < updateEvery {
		return false // this release already failed to install today
	}

	logger.Printf("updating %s → %s", b.Version, latest)
	exe, err := updateTarget()
	if err == nil {
		ictx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		err = installRelease(ictx, b, server, m, exe)
		cancel()
	}
	if err == nil {
		if got := installedVersion(); got == "" || versionLess(got, latest) {
			err = fmt.Errorf("installed binary reports version %q, expected %s", got, latest)
		}
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return false
		}
		u.FailedVersion, u.FailedAt, u.LastError = latest, now, err.Error()
		logger.Printf("update failed: %v", err)
		return false
	}
	u.FailedVersion, u.UpdatedFrom, u.UpdatedAt = "", b.Version, now
	logger.Printf("updated to %s", latest)
	return true
}

// updateStatusLine summarises auto-update for `tally status`.
func updateStatusLine(b Build, cfg *config.Config, st *state.Store) string {
	u := loadUpdateState(st)
	var parts []string
	switch why := selfUpdateBlocker(b); {
	case !cfg.AutoUpdateEnabled():
		parts = append(parts, "auto-update off")
	case why != "":
		parts = append(parts, "auto-update unavailable: "+why)
	default:
		parts = append(parts, "auto (daily)")
	}
	if u.Latest != "" && !versionLess(u.Latest, b.Version) {
		if versionLess(b.Version, u.Latest) {
			parts = append(parts, "update available: "+u.Latest)
		} else {
			parts = append(parts, "latest "+u.Latest)
		}
	}
	if !u.LastCheck.IsZero() {
		parts = append(parts, "checked "+ago(u.LastCheck))
	}
	if u.LastError != "" && !strings.HasPrefix(u.LastError, "auto-update off") {
		parts = append(parts, "last error: "+u.LastError)
	}
	return strings.Join(parts, " · ")
}
