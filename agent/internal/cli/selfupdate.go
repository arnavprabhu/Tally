package cli

// Self-update. Releases publish <server>/downloads/version.txt next to the tarballs and
// checksums; `tally update` and the daemon's daily check compare it with this build's
// version and, when newer, run the server's install.sh (which verifies the tarball's
// sha256) against the directory this binary lives in.

import (
	"bytes"
	"context"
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
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/service"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

const (
	updateEvery     = 24 * time.Hour
	updateJitter    = time.Hour // spread a fleet's checks
	updateStateFile = "update.json"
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

func httpGet(ctx context.Context, url, ua string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// latestVersion reads the published release version.
func latestVersion(ctx context.Context, b Build, server string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := httpGet(ctx, server+"/downloads/version.txt", runtime.UserAgent(b.Version), 64)
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(body))
	if !releaseVersionRE.MatchString(v) {
		return "", fmt.Errorf("unexpected version %q from %s", v, server)
	}
	return v, nil
}

// fetchInstaller downloads install.sh and rejects anything that is not a shell script
// (error pages, empty bodies, captive portals).
func fetchInstaller(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	body, err := httpGet(ctx, url, "tally-updater", 1<<20)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(body, []byte("#!")) {
		return nil, fmt.Errorf("%s did not return an installer script", url)
	}
	return body, nil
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

// installDir is the directory of the running tally binary, or "" if unknown.
func installDir() string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// Test seams.
var (
	selfUpdateBlocker = defaultSelfUpdateBlocker
	installedVersion  = defaultInstalledVersion
)

// defaultSelfUpdateBlocker explains why this binary must not replace itself ("" = ok).
func defaultSelfUpdateBlocker(b Build) string {
	if b.Version == "" || b.Version == "dev" || !releaseVersionRE.MatchString(b.Version) {
		return "development build (" + b.Version + ")"
	}
	exe, err := executable()
	if err != nil {
		return "cannot locate the running binary"
	}
	for _, managed := range []string{"/Cellar/", "/nix/store/", "go-build"} {
		if strings.Contains(exe, managed) {
			return "managed install (" + exe + ")"
		}
	}
	if strings.HasPrefix(exe, os.TempDir()) {
		return "temporary binary (" + exe + ")"
	}
	// The installer swaps the file atomically inside its directory.
	f, err := os.CreateTemp(filepath.Dir(exe), ".tally-write-test-*")
	if err != nil {
		return filepath.Dir(exe) + " is not writable"
	}
	f.Close()
	os.Remove(f.Name())
	return ""
}

// runInstaller downloads and runs the server's install.sh against this binary's
// directory. The installer never touches the service here; callers restart it.
func runInstaller(ctx context.Context, server string, out, errOut io.Writer, quiet bool) error {
	url := server + "/install.sh"
	// Download first and check the result: with `curl … | sh` a failed download
	// feeds sh an empty script, which "succeeds" without updating anything.
	script, err := fetchInstaller(url)
	if err != nil {
		return fmt.Errorf("could not download the installer: %w", err)
	}
	f, err := os.CreateTemp("", "tally-install-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(script); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "sh", f.Name())
	cmd.Env = append(os.Environ(), "TALLY_SKIP_SERVICE=1")
	if quiet {
		cmd.Env = append(cmd.Env, "TALLY_QUIET=1")
	}
	// Update this binary where it lives (a custom TALLY_INSTALL_DIR install, or the
	// path the background service runs), not the installer's default ~/.local/bin.
	if os.Getenv("TALLY_INSTALL_DIR") == "" {
		if dir := installDir(); dir != "" {
			cmd.Env = append(cmd.Env, "TALLY_INSTALL_DIR="+dir)
		}
	}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("installer failed: %w", err)
	}
	return nil
}

// defaultInstalledVersion asks the binary on disk (possibly just replaced) for its version.
func defaultInstalledVersion() string {
	exe, err := executable()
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

	latest, verr := latestVersion(ctx, b, server)
	switch {
	case verr != nil && *check:
		return fmt.Errorf("could not check for updates: %w", verr)
	case verr != nil:
		fmt.Fprintf(stderr, "could not read the latest version (%v); reinstalling anyway\n", verr)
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
	}

	fmt.Fprintf(stdout, "downloading %s/install.sh\n", server)
	if err := runInstaller(ctx, server, stdout, stderr, false); err != nil {
		return err
	}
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
	latest, err := latestVersion(ctx, b, server)
	if err != nil {
		u.LastError = err.Error()
		// Offline or server hiccup: try again in an hour rather than a day.
		u.NextCheck = now.Add(time.Hour)
		logger.Printf("update check failed: %v", err)
		return false
	}
	u.Latest, u.LastError = latest, ""
	if !versionLess(b.Version, latest) {
		return false
	}
	if u.FailedVersion == latest && now.Sub(u.FailedAt) < updateEvery {
		return false // this release already failed to install today
	}

	logger.Printf("updating %s → %s", b.Version, latest)
	var buf bytes.Buffer
	ictx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	err = runInstaller(ictx, server, &buf, &buf, true)
	cancel()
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
		logger.Printf("update failed: %v\n%s", err, strings.TrimSpace(buf.String()))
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
