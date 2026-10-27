package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/service"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

func cmdVersion(b Build) error {
	fmt.Fprintf(stdout, "tally %s (%s/%s) pricing %s\n", b.Version, goruntime.GOOS, goruntime.GOARCH, pricing.Version())
	return nil
}

/* ───────── login / logout ───────── */

func openBrowser(url string) bool {
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return false
		}
		if _, err := exec.LookPath("xdg-open"); err != nil {
			return false
		}
		cmd = exec.Command("xdg-open", url)
	default:
		return false
	}
	return cmd.Start() == nil
}

func cmdLogin(b Build, args []string) error {
	fs := newFlags("login")
	server := fs.String("server", "", "server URL (default $TALLY_SERVER or "+b.DefaultServer+")")
	noBrowser := fs.Bool("no-browser", false, "don't open a browser")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	srv := strings.TrimRight(*server, "/")
	if srv == "" {
		srv = cfg.ServerURL(b.DefaultServer)
	}
	ctx, cancel := signalContext()
	defer cancel()

	client := upload.New(srv, "", runtime.UserAgent(b.Version))
	dev := runtime.DeviceInfo()
	ds, err := client.StartDevice(ctx, "tally-agent", b.Version, dev)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", srv, err)
	}
	url := ds.VerificationURIComplete
	if url == "" {
		url = ds.VerificationURI + "?code=" + ds.UserCode
	}
	fmt.Fprintf(stdout, "\n  code   %s\n  open   %s\n\n", ds.UserCode, url)
	if !*noBrowser && openBrowser(url) {
		fmt.Fprintln(stdout, "opened your browser — approve this device there.")
	} else {
		fmt.Fprintln(stdout, "open the URL above on any device and approve.")
	}
	fmt.Fprintln(stdout, "waiting for approval… (ctrl-c to cancel)")

	res, err := client.WaitForToken(ctx, ds)
	switch {
	case errors.Is(err, upload.ErrDenied):
		return errors.New("request denied in the browser")
	case errors.Is(err, upload.ErrExpired):
		return errors.New("code expired — run `tally login` again")
	case errors.Is(err, context.Canceled):
		return errors.New("cancelled")
	case err != nil:
		return err
	}
	cfg.Server = srv
	if srv == b.DefaultServer && os.Getenv("TALLY_SERVER") == "" {
		cfg.Server = "" // follow the build default
	}
	cfg.Token, cfg.DeviceID, cfg.UserEmail = res.Token, res.DeviceID, res.User.Email
	if err := cfg.Save(); err != nil {
		return err
	}
	if st, err := openStore(); err == nil {
		_ = st.ResetUploaded()
	}
	who := res.User.Email
	if who == "" {
		who = res.User.Name
	}
	fmt.Fprintf(stdout, "\nlogged in as %s · device %s (%s)\n", who, dev.Hostname, short(res.DeviceID))
	fmt.Fprintln(stdout, "\nnext:\n  tally sync              upload now\n  tally service install   keep syncing in the background")
	return nil
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func cmdLogout(b Build, args []string) error {
	fs := newFlags("logout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	had := cfg.Token != ""
	cfg.Token, cfg.DeviceID, cfg.UserEmail = "", "", ""
	if err := cfg.Save(); err != nil {
		return err
	}
	if had {
		fmt.Fprintln(stdout, "logged out. revoke the device in the dashboard (machines) to invalidate the old token.")
	} else {
		fmt.Fprintln(stdout, "not logged in.")
	}
	if service.GetStatus(homeDir()).Installed {
		fmt.Fprintln(stdout, "the background service is still installed: tally service uninstall")
	}
	return nil
}

/* ───────── status ───────── */

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func row(k, v string) { fmt.Fprintf(stdout, "%-11s %s\n", k, v) }

func cmdStatus(b Build, args []string) error {
	fs := newFlags("status")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "tally %s\n\n", b.Version)
	row("server", cfg.ServerURL(b.DefaultServer))
	if tok := cfg.AuthToken(); tok != "" {
		acct := cfg.UserEmail
		if acct == "" {
			acct = "(unknown)"
		}
		row("account", acct)
		if cfg.DeviceID != "" {
			row("device", runtime.DeviceInfo().Hostname+" · "+cfg.DeviceID)
		}
		src := "config"
		if os.Getenv("TALLY_TOKEN") != "" {
			src = "TALLY_TOKEN"
		}
		row("token", config.Mask(tok)+" ("+src+")")
	} else {
		row("account", "not logged in — run `tally login`")
	}
	row("config", tildify(cfg.FilePath()))
	row("state", tildify(st.Dir))
	svc := service.GetStatus(homeDir())
	switch {
	case svc.Running:
		row("service", svc.Detail)
	case svc.Installed:
		row("service", "installed, not running ("+svc.Detail+")")
	default:
		row("service", "not installed — run `tally service install`")
	}
	if ls, _ := st.LoadLastSync(); ls != nil {
		line := ls.At.Local().Format("2006-01-02 15:04") + " (" + ago(ls.At) + ")"
		if ls.OK {
			line += fmt.Sprintf(" ok · %d rows · %d limits · %d accounts", ls.UploadedUsage, ls.UploadedLimits, ls.Accounts)
		} else {
			line += " FAILED: " + ls.Error
			if !ls.LastSuccessAt.IsZero() {
				line += " (last ok " + ago(ls.LastSuccessAt) + ")"
			}
		}
		row("last sync", line)
		for _, p := range ls.Providers {
			if p.Error != "" {
				row("", p.ID+": "+p.Error)
			}
		}
	} else {
		row("last sync", "never")
	}
	row("pricing", pricing.Version())

	rt := newRuntimeWith(b, cfg, st, nil, false, nil)
	var on, off []string
	total := 0
	for _, s := range rt.Statuses() {
		total++
		if !s.Detected {
			continue
		}
		if s.Enabled {
			on = append(on, s.Info.ID)
		} else {
			off = append(off, s.Info.ID)
		}
	}
	fmt.Fprintln(stdout)
	if len(on) == 0 {
		row("providers", fmt.Sprintf("none detected (%d known) — see `tally providers`", total))
	} else {
		row("providers", strings.Join(on, ", "))
	}
	if len(off) > 0 {
		row("disabled", strings.Join(off, ", "))
	}
	return nil
}

/* ───────── update ───────── */

// fetchInstaller downloads install.sh and rejects anything that is not a shell script
// (error pages, empty bodies, captive portals).
func fetchInstaller(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(body, []byte("#!")) {
		return nil, fmt.Errorf("%s did not return an installer script", url)
	}
	return body, nil
}

// installDir is the directory of the running tally binary (symlinks resolved), or ""
// when it cannot be determined.
func installDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe)
}

func cmdUpdate(b Build, args []string) error {
	fs := newFlags("update")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	url := cfg.ServerURL(b.DefaultServer) + "/install.sh"
	// Download first and check the result: with `curl … | sh` a failed download
	// feeds sh an empty script, which "succeeds" without updating anything.
	fmt.Fprintf(stdout, "downloading %s\n", url)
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
	cmd := exec.Command("sh", f.Name())
	cmd.Env = os.Environ()
	// Update this binary where it lives (a custom TALLY_INSTALL_DIR install, or the
	// path the background service runs), not the installer's default ~/.local/bin.
	if os.Getenv("TALLY_INSTALL_DIR") == "" {
		if dir := installDir(); dir != "" {
			cmd.Env = append(cmd.Env, "TALLY_INSTALL_DIR="+dir)
		}
	}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("installer failed: %w", err)
	}
	if service.GetStatus(homeDir()).Installed {
		if err := service.Restart(); err != nil {
			fmt.Fprintf(stderr, "could not restart the service: %v\n", err)
		} else {
			fmt.Fprintln(stdout, "restarted the background service")
		}
	}
	return nil
}
