package cli

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/service"
	"github.com/arnavprabhu/tally/agent/internal/state"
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

// checkVerificationURL vets the approval URL the server sent before it is printed or
// handed to open / xdg-open: it must be a plain https page (http only for a loopback
// dev server). sameHost reports whether it is on the server's own host; only then is
// it opened automatically.
func checkVerificationURL(raw, server string) (sameHost bool, err error) {
	u, err := neturl.Parse(raw)
	s, serr := neturl.Parse(server)
	if err != nil || serr != nil || u.User != nil || u.Host == "" {
		return false, fmt.Errorf("%s sent an invalid approval URL (%q)", server, raw)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && config.IsLoopbackHost(u.Hostname()):
	default:
		return false, fmt.Errorf("%s sent an approval URL that is not https (%q)", server, raw)
	}
	return strings.EqualFold(u.Host, s.Host) && u.Scheme == s.Scheme, nil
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
	if err := config.CheckServerURL(srv); err != nil {
		return err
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
	sameHost, err := checkVerificationURL(url, srv)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\n  code   %s\n  open   %s\n\n", ds.UserCode, url)
	if !*noBrowser && sameHost && openBrowser(url) {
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
	// A running daemon watches the config file and syncs within seconds of a login.
	if svc := service.GetStatus(homeDir(), config.StateDir()); svc.Running {
		fmt.Fprintln(stdout, "\nthe background service is running and will sync in a few seconds.")
	} else if svc.Installed {
		fmt.Fprintln(stdout, "\nthe background service is installed but not running ("+svc.Detail+") — run `tally service install` to restart it.")
	} else {
		fmt.Fprintln(stdout, "\nnext:\n  tally sync              upload now\n  tally service install   keep syncing in the background")
	}
	return nil
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// cmdServer prints the server this machine uses, or remembers one for the next
// `tally login`. The installer calls it with the URL it was downloaded from, so a plain
// `tally login` reaches the right install without the binary having a server built in.
func cmdServer(b Build, args []string) error {
	fs := newFlags("server")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	current := cfg.ServerURL(b.DefaultServer)
	if fs.NArg() == 0 {
		fmt.Fprintln(stdout, current)
		return nil
	}
	if fs.NArg() > 1 {
		return usageErr("usage: tally server [URL]")
	}
	srv := strings.TrimRight(fs.Arg(0), "/")
	if err := config.CheckServerURL(srv); err != nil {
		return err
	}
	if cfg.Token != "" && srv != current {
		return fmt.Errorf("this machine is linked to %s; run `tally logout` first, then `tally login --server %s`", current, srv)
	}
	cfg.Server = srv
	if srv == b.DefaultServer {
		cfg.Server = "" // follow the build default
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "server set to %s\n", srv)
	return nil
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
	revoked := false
	if had {
		// Revoke server-side first so a copied token dies with the logout.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		c := upload.New(cfg.ServerURL(b.DefaultServer), cfg.Token, runtime.UserAgent(b.Version))
		err := c.RevokeSelf(ctx)
		cancel()
		revoked = err == nil || errors.Is(err, upload.ErrUnauthorized) // already revoked
	}
	cfg.Token, cfg.DeviceID, cfg.UserEmail = "", "", ""
	if err := cfg.Save(); err != nil {
		return err
	}
	switch {
	case had && revoked:
		fmt.Fprintln(stdout, "logged out. this device's token was revoked on the server.")
	case had:
		fmt.Fprintln(stdout, "logged out locally, but the server could not be reached to revoke the token — revoke this machine in the dashboard (machines).")
	default:
		fmt.Fprintln(stdout, "not logged in.")
	}
	if service.GetStatus(homeDir(), config.StateDir()).Installed {
		fmt.Fprintln(stdout, "the background service stays installed and idles until the next `tally login` (remove it: tally service uninstall)")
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
	svc := service.GetStatus(homeDir(), config.StateDir())
	switch {
	case svc.Running:
		row("service", svc.Detail+" · "+string(svc.Mode))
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
	row("updates", updateStatusLine(b, cfg, st))
	row("pricing", pricingStatusLine(b, cfg, st))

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

// pricingStatusLine summarises the price table for `tally status`.
func pricingStatusLine(b Build, cfg *config.Config, st *state.Store) string {
	parts := []string{pricing.Version()}
	ls := livePrices(b, st).Status()
	if !cfg.LivePricingEnabled() {
		parts = append(parts, "live prices off")
	} else {
		parts = append(parts, "live")
		if !ls.OKAt.IsZero() {
			parts = append(parts, "checked "+ago(ls.OKAt))
		}
		if ls.Error != "" {
			parts = append(parts, "last error: "+ls.Error)
		}
	}
	if !ls.ChangedAt.IsZero() {
		parts = append(parts, "prices last changed "+ago(ls.ChangedAt))
	}
	return strings.Join(parts, " · ")
}
