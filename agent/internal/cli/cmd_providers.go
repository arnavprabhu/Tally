package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/service"
)

/* ───────── providers ───────── */

func kinds(ks []core.Kind) string {
	var s []string
	for _, k := range ks {
		switch k {
		case core.KindLocalLogs:
			s = append(s, "logs")
		case core.KindLocalAuth:
			s = append(s, "auth")
		case core.KindAPIKey:
			s = append(s, "key")
		default:
			s = append(s, string(k))
		}
	}
	return strings.Join(s, "+")
}

func yn(b bool) string {
	if b {
		return "yes"
	}
	return "-"
}

func cmdProviders(b Build, args []string) error {
	if len(args) > 0 && (args[0] == "enable" || args[0] == "disable") {
		return cmdProviderToggle(args[0] == "enable", args[1:])
	}
	if len(args) > 0 && args[0] == "set" {
		return cmdProviderSet(args[1:])
	}
	fs := newFlags("providers")
	detected := fs.Bool("detected", false, "only show detected providers")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageErr("unknown subcommand %q (use enable|disable <id>)", fs.Arg(0))
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	rt := newRuntimeWith(b, cfg, st, nil, isTTY(os.Stdin), nil)
	sts := rt.Statuses()
	if *asJSON {
		type item struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Kinds       []string `json:"kinds"`
			Detected    bool     `json:"detected"`
			Enabled     bool     `json:"enabled"`
			KeySource   string   `json:"key_source,omitempty"`
			EnvKeys     []string `json:"env_keys,omitempty"`
			Description string   `json:"description,omitempty"`
			Docs        string   `json:"docs,omitempty"`
		}
		out := []item{}
		for _, s := range sts {
			if *detected && !s.Detected {
				continue
			}
			var ks []string
			for _, k := range s.Info.Kinds {
				ks = append(ks, string(k))
			}
			out = append(out, item{s.Info.ID, s.Info.Name, ks, s.Detected, s.Enabled, s.KeyFrom, s.Info.EnvKeys, s.Info.Description, s.Info.Docs})
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	if len(sts) == 0 {
		fmt.Fprintln(stdout, "no providers compiled into this build")
		return nil
	}
	nDet, nActive := 0, 0
	fmt.Fprintf(stdout, "%-18s %-26s %-14s %-9s %-8s %s\n", "ID", "NAME", "KIND", "DETECTED", "ENABLED", "NOTES")
	for _, s := range sts {
		if s.Detected {
			nDet++
			if s.Enabled {
				nActive++
			}
		}
		if *detected && !s.Detected {
			continue
		}
		note := s.Info.Description
		if s.KeyFrom != "" {
			note = "key: " + s.KeyFrom
		} else if len(s.Info.EnvKeys) > 0 && !s.Detected {
			note = "tally keys set " + s.Info.ID + " (or $" + s.Info.EnvKeys[0] + ")"
		}
		if s.Error != "" {
			note = "detect error: " + s.Error
		}
		fmt.Fprintf(stdout, "%-18s %-26s %-14s %-9s %-8s %s\n", s.Info.ID, trunc(s.Info.Name, 26), kinds(s.Info.Kinds), yn(s.Detected), yn(s.Enabled), trunc(note, 60))
	}
	fmt.Fprintf(stdout, "\n%d providers · %d detected · %d will sync\n", len(sts), nDet, nActive)
	return nil
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func cmdProviderToggle(on bool, args []string) error {
	if len(args) != 1 {
		return usageErr("usage: tally providers enable|disable <id>")
	}
	id := strings.ToLower(strings.TrimSpace(args[0]))
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if _, ok := core.Get(id); !ok {
		if len(core.All()) > 0 {
			return fmt.Errorf("unknown provider %q — see `tally providers`", id)
		}
	}
	cfg.SetEnabled(id, on)
	if err := cfg.Save(); err != nil {
		return err
	}
	if on {
		fmt.Fprintf(stdout, "enabled %s\n", id)
	} else {
		fmt.Fprintf(stdout, "disabled %s\n", id)
	}
	return nil
}

// cmdProviderSet sets per-provider options: tally providers set <id> key=value [key=value...]
// An empty value (key=) removes the option.
func cmdProviderSet(args []string) error {
	if len(args) < 2 {
		return usageErr("usage: tally providers set <id> key=value [key=value...]  (e.g. tally providers set claude keychain=1)")
	}
	id := strings.ToLower(strings.TrimSpace(args[0]))
	if _, ok := core.Get(id); !ok && len(core.All()) > 0 {
		return fmt.Errorf("unknown provider %q — see `tally providers`", id)
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]*config.ProviderConfig{}
	}
	p := cfg.Providers[id]
	if p == nil {
		p = &config.ProviderConfig{}
		cfg.Providers[id] = p
	}
	if p.Options == nil {
		p.Options = map[string]string{}
	}
	for _, kv := range args[1:] {
		k, v, ok := strings.Cut(kv, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return usageErr("bad option %q (want key=value)", kv)
		}
		if v == "" {
			delete(p.Options, k)
			fmt.Fprintf(stdout, "%s: unset %s\n", id, k)
		} else {
			p.Options[k] = v
			fmt.Fprintf(stdout, "%s: %s=%s\n", id, k, v)
		}
	}
	return cfg.Save()
}

/* ───────── keys ───────── */

func cmdKeys(b Build, args []string) error {
	if len(args) == 0 {
		return usageErr("usage: tally keys set|rm <id> | tally keys ls")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	switch args[0] {
	case "ls", "list":
		return keysList(cfg)
	case "set", "add":
		if len(args) != 2 {
			return usageErr("usage: tally keys set <id>   (the key is read from stdin or a hidden prompt)")
		}
		return keysSet(cfg, strings.ToLower(args[1]))
	case "rm", "remove", "delete":
		if len(args) != 2 {
			return usageErr("usage: tally keys rm <id>")
		}
		id := strings.ToLower(args[1])
		p := cfg.Providers[id]
		if p == nil || p.APIKey == "" {
			fmt.Fprintf(stdout, "no stored key for %s\n", id)
			return nil
		}
		p.APIKey = ""
		cfg.Prune()
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed key for %s\n", id)
		return nil
	}
	return usageErr("unknown keys subcommand %q", args[0])
}

func keysList(cfg *config.Config) error {
	type row struct{ id, masked, src string }
	var rows []row
	seen := map[string]bool{}
	for _, p := range core.All() {
		info := p.Info()
		if k, src := cfg.APIKey(info.ID, info.EnvKeys); k != "" {
			rows = append(rows, row{info.ID, config.Mask(k), src})
			seen[info.ID] = true
		}
	}
	for id, p := range cfg.Providers {
		if !seen[id] && p != nil && p.APIKey != "" {
			rows = append(rows, row{id, config.Mask(p.APIKey), "config (unknown provider)"})
		}
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "no API keys configured — `tally keys set <id>`")
		return nil
	}
	fmt.Fprintf(stdout, "%-18s %-22s %s\n", "PROVIDER", "KEY", "SOURCE")
	for _, r := range rows {
		fmt.Fprintf(stdout, "%-18s %-22s %s\n", r.id, r.masked, r.src)
	}
	return nil
}

func keysSet(cfg *config.Config, id string) error {
	p, known := core.Get(id)
	if !known && len(core.All()) > 0 {
		return fmt.Errorf("unknown provider %q — see `tally providers`", id)
	}
	if known {
		hasKeyKind := false
		for _, k := range p.Info().Kinds {
			if k == core.KindAPIKey {
				hasKeyKind = true
			}
		}
		if !hasKeyKind {
			fmt.Fprintf(stderr, "note: %s does not use an API key; storing it anyway\n", id)
		}
	}
	key, err := readSecret(fmt.Sprintf("API key for %s (input hidden): ", id))
	if err != nil {
		return err
	}
	if key == "" {
		return errors.New("empty key — nothing saved")
	}
	cfg.Provider(id).APIKey = key
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "saved key for %s (%s) in %s (0600)\n", id, config.Mask(key), tildify(cfg.FilePath()))
	if !cfg.Enabled(id, true) {
		fmt.Fprintf(stdout, "%s is disabled — tally providers enable %s\n", id, id)
	}
	return nil
}

// readSecret reads a secret from piped stdin, or prompts with echo disabled via stty.
func readSecret(prompt string) (string, error) {
	if !isTTY(os.Stdin) {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	fmt.Fprint(stderr, prompt)
	restore := func() {}
	if sttyRun("-echo") == nil {
		restore = func() { _ = sttyRun("echo") }
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		done := make(chan struct{})
		defer close(done)
		defer signal.Stop(sig)
		go func() {
			select {
			case <-sig:
				_ = sttyRun("echo")
				fmt.Fprintln(stderr)
				os.Exit(130)
			case <-done:
			}
		}()
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	restore()
	fmt.Fprintln(stderr)
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func sttyRun(arg string) error {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

/* ───────── service ───────── */

func cmdService(b Build, args []string) error {
	if len(args) != 1 {
		return usageErr("usage: tally service install|uninstall|status")
	}
	home := homeDir()
	switch args[0] {
	case "install":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		if strings.Contains(exe, "go-build") || strings.HasPrefix(exe, os.TempDir()) {
			return fmt.Errorf("refusing to install a temporary binary (%s) — install tally first", exe)
		}
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		if cfg.AuthToken() == "" {
			fmt.Fprintln(stdout, "warning: not logged in yet — the daemon will idle until you run `tally login`")
		}
		env := map[string]string{}
		if p := os.Getenv("PATH"); p != "" {
			env["PATH"] = p
		}
		for _, k := range []string{"TALLY_CONFIG_DIR", "TALLY_STATE_DIR", "TALLY_SERVER", "XDG_CONFIG_HOME", "XDG_STATE_HOME"} {
			if v := os.Getenv(k); v != "" {
				env[k] = v
			}
		}
		advice, err := service.Install(service.Spec{Executable: exe, StateDir: config.StateDir(), Home: home, Env: env})
		if err != nil {
			return err
		}
		for _, a := range advice {
			fmt.Fprintln(stdout, a)
		}
		var envOnly []string
		for _, p := range core.All() {
			info := p.Info()
			if _, src := cfg.APIKey(info.ID, info.EnvKeys); src != "" && src != "config" {
				envOnly = append(envOnly, info.ID+" ($"+src+")")
			}
		}
		if len(envOnly) > 0 {
			fmt.Fprintln(stdout, "note: the service does not see your shell env; store these keys with `tally keys set <id>`:")
			fmt.Fprintln(stdout, "  "+strings.Join(envOnly, ", "))
		}
		return nil
	case "uninstall", "remove":
		if err := service.Uninstall(home); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "service removed")
		return nil
	case "status":
		s := service.GetStatus(home)
		row("unit", tildify(s.Path))
		row("installed", yn(s.Installed))
		row("running", yn(s.Running))
		if s.Detail != "" {
			row("detail", s.Detail)
		}
		row("logs", tildify(filepath.Join(config.StateDir(), "agent.log")))
		return nil
	}
	return usageErr("unknown service subcommand %q", args[0])
}
