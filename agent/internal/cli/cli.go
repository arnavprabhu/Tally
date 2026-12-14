// Package cli implements the `tally` command line (stdlib flag only).
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/arnavprabhu/tally/agent/internal/cache"
	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/legal"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

// Build carries ldflags-injected values.
type Build struct {
	Version       string
	DefaultServer string
}

var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

const usage = `tally — AI usage & cost tracker agent

usage: tally <command> [flags]

  login [--server URL]          connect this machine to your Tally account
  server [URL]                  show, or set before login, the Tally server this machine uses
  logout                        forget the device token
  status                        server, device, last sync, detected providers
  sync [--dry-run] [--provider id] [--json] [--full]
                                collect + upload once (dry-run prints the payload)
  daemon                        sync forever (what the service runs)
  service install|uninstall|status
                                run the daemon in the background (launchd / systemd --user)
  providers [--detected|--json] list providers (detected / enabled / kind)
  providers enable|disable <id>
  providers set <id> k=v        set a provider option (e.g. claude keychain=1)
  keys set <id>                 store an API key (read from stdin or a hidden prompt)
  keys rm <id>
  keys ls                       list configured keys (masked)
  version
  update                        re-run the installer
  licenses                      third-party software notices

env: TALLY_SERVER, TALLY_TOKEN, TALLY_CONFIG_DIR, TALLY_STATE_DIR, XDG_CONFIG_HOME, XDG_STATE_HOME,
     TALLY_AUTO_UPDATE=0, TALLY_LIVE_PRICING=0, TALLY_PRICING_URL
`

// Main runs the CLI and returns the exit code.
func Main(args []string, b Build) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	// Price with this machine's live table when a sync has saved one (else the table
	// built into the binary). Read lazily, on the first lookup.
	pricing.UseLiveFile(filepath.Join(config.StateDir(), pricing.LiveFile))
	var err error
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version", "-v":
		err = cmdVersion(b)
	case "login":
		err = cmdLogin(b, rest)
	case "logout":
		err = cmdLogout(b, rest)
	case "server":
		err = cmdServer(b, rest)
	case "status":
		err = cmdStatus(b, rest)
	case "sync":
		err = cmdSync(b, rest)
	case "daemon":
		err = cmdDaemon(b, rest)
	case "service":
		err = cmdService(b, rest)
	case "providers", "provider":
		err = cmdProviders(b, rest)
	case "keys", "key":
		err = cmdKeys(b, rest)
	case "update":
		err = cmdUpdate(b, rest)
	case "licenses", "license", "notices":
		_, err = io.WriteString(stdout, legal.ThirdPartyNotices)
	default:
		fmt.Fprintf(stderr, "tally: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		var ue usageError
		if errors.As(err, &ue) {
			fmt.Fprintf(stderr, "tally %s: %s\n", cmd, ue.msg)
			return 2
		}
		fmt.Fprintf(stderr, "tally %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

type usageError struct{ msg string }

func (u usageError) Error() string { return u.msg }

func usageErr(format string, args ...any) error { return usageError{fmt.Sprintf(format, args...)} }

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("tally "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// listFlag accepts repeated and comma-separated values.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*l = append(*l, strings.ToLower(p))
		}
	}
	return nil
}

func isTTY(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func loadConfig() (*config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", config.Path(), err)
	}
	return cfg, nil
}

func openStore() (*state.Store, error) { return state.New(config.StateDir()) }

func cachePath(st *state.Store) string { return st.Path("filecache.gob") }

// newRuntime wires config, state and the file cache.
func newRuntime(b Build, cfg *config.Config, st *state.Store, interactive bool, logf func(string, ...any)) *runtime.Runtime {
	return newRuntimeWith(b, cfg, st, cache.Open(cachePath(st), b.Version), interactive, logf)
}

// newRuntimeWith uses the given cache (nil → no caching; fine for Detect-only use).
func newRuntimeWith(b Build, cfg *config.Config, st *state.Store, fc *cache.Cache, interactive bool, logf func(string, ...any)) *runtime.Runtime {
	rt := &runtime.Runtime{
		Cfg: cfg, Store: st, Cache: fc, Version: b.Version,
		Server: cfg.ServerURL(b.DefaultServer), Interactive: interactive, Logf: logf,
	}
	if cfg.LivePricingEnabled() && st != nil {
		rt.Prices = livePrices(b, st)
	}
	return rt
}

// livePrices is the refresher behind live model prices (see pricing.Live).
func livePrices(b Build, st *state.Store) *pricing.Live {
	return &pricing.Live{Dir: st.Dir, Builder: b.Version, UserAgent: runtime.UserAgent(b.Version), URL: os.Getenv("TALLY_PRICING_URL")}
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// tildify shortens paths under $HOME for display.
func tildify(p string) string {
	h := homeDir()
	if h != "" && strings.HasPrefix(p, h+string(os.PathSeparator)) {
		return "~" + p[len(h):]
	}
	return p
}
