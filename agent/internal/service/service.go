// Package service installs the agent as a per-user background service:
// launchd LaunchAgent on macOS, systemd --user unit on Linux.
package service

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
)

// Label is the launchd label / systemd unit base name.
const (
	Label    = "com.tally.agent"
	UnitName = "tally.service"
)

// Spec describes what to install.
type Spec struct {
	Executable string // absolute path to the tally binary
	StateDir   string // logs go to <StateDir>/agent.log
	Home       string
	Env        map[string]string // extra environment (PATH, TALLY_CONFIG_DIR, ...)
}

// Status is a human summary.
type Status struct {
	Installed bool
	Running   bool
	Path      string
	Detail    string
}

// Path returns the unit/plist path for this OS.
func Path(home string) string {
	if goruntime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", Label+".plist")
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" || !filepath.IsAbs(cfg) {
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "systemd", "user", UnitName)
}

// LaunchdPlist renders the LaunchAgent plist.
func LaunchdPlist(s Spec) string {
	var b strings.Builder
	esc := html.EscapeString
	log := filepath.Join(s.StateDir, "agent.log")
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + Label + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + esc(s.Executable) + `</string>
    <string>daemon</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ThrottleInterval</key>
  <integer>30</integer>
  <key>ProcessType</key>
  <string>Background</string>
  <key>LowPriorityIO</key>
  <true/>
  <key>StandardOutPath</key>
  <string>` + esc(log) + `</string>
  <key>StandardErrorPath</key>
  <string>` + esc(log) + `</string>
`)
	if len(s.Env) > 0 {
		b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
		for _, k := range sortedKeys(s.Env) {
			b.WriteString("    <key>" + esc(k) + "</key>\n    <string>" + esc(s.Env[k]) + "</string>\n")
		}
		b.WriteString("  </dict>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// SystemdUnit renders the systemd user unit.
func SystemdUnit(s Spec) string {
	log := filepath.Join(s.StateDir, "agent.log")
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=Tally AI usage agent\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\n")
	b.WriteString("ExecStart=" + systemdQuote(s.Executable) + " daemon\n")
	b.WriteString("Restart=always\nRestartSec=30\nNice=10\n")
	for _, k := range sortedKeys(s.Env) {
		b.WriteString("Environment=" + systemdQuote(k+"="+s.Env[k]) + "\n")
	}
	b.WriteString("StandardOutput=append:" + log + "\nStandardError=append:" + log + "\n\n[Install]\nWantedBy=default.target\n")
	return b.String()
}

func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return strconv.Quote(s)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func guiDomain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

// Install writes and starts the service. Returns lines of advice to print.
func Install(s Spec) ([]string, error) {
	if err := os.MkdirAll(s.StateDir, 0o700); err != nil {
		return nil, err
	}
	p := Path(s.Home)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	switch goruntime.GOOS {
	case "darwin":
		if err := os.WriteFile(p, []byte(LaunchdPlist(s)), 0o644); err != nil {
			return nil, err
		}
		_, _ = run("launchctl", "bootout", guiDomain()+"/"+Label)
		if out, err := run("launchctl", "bootstrap", guiDomain(), p); err != nil {
			if out2, err2 := run("launchctl", "load", "-w", p); err2 != nil {
				return nil, fmt.Errorf("launchctl bootstrap failed: %s / load: %s", out, out2)
			}
		}
		_, _ = run("launchctl", "kickstart", guiDomain()+"/"+Label)
		return []string{"installed " + p, "logs: " + filepath.Join(s.StateDir, "agent.log")}, nil
	case "linux":
		if err := os.WriteFile(p, []byte(SystemdUnit(s)), 0o644); err != nil {
			return nil, err
		}
		if _, err := exec.LookPath("systemctl"); err != nil {
			return []string{"wrote " + p, "systemctl not found — start `tally daemon` some other way (e.g. cron @reboot)"}, nil
		}
		if out, err := run("systemctl", "--user", "daemon-reload"); err != nil {
			return nil, fmt.Errorf("systemctl --user daemon-reload: %s", out)
		}
		if out, err := run("systemctl", "--user", "enable", "--now", UnitName); err != nil {
			return nil, fmt.Errorf("systemctl --user enable --now: %s", out)
		}
		_, _ = run("systemctl", "--user", "restart", UnitName)
		advice := []string{"installed " + p, "logs: " + filepath.Join(s.StateDir, "agent.log")}
		user := os.Getenv("USER")
		if user == "" {
			user = "$USER"
		}
		if out, _ := run("loginctl", "show-user", user, "--property=Linger"); !strings.Contains(out, "Linger=yes") {
			advice = append(advice, "to keep tally running after you log out, run: loginctl enable-linger "+user)
		}
		return advice, nil
	}
	return nil, fmt.Errorf("service install is not supported on %s — run `tally daemon` yourself", goruntime.GOOS)
}

// Uninstall stops and removes the service.
func Uninstall(home string) error {
	p := Path(home)
	switch goruntime.GOOS {
	case "darwin":
		if _, err := run("launchctl", "bootout", guiDomain()+"/"+Label); err != nil {
			_, _ = run("launchctl", "unload", "-w", p)
		}
	case "linux":
		if _, err := exec.LookPath("systemctl"); err == nil {
			_, _ = run("systemctl", "--user", "disable", "--now", UnitName)
		}
	default:
		return fmt.Errorf("not supported on %s", goruntime.GOOS)
	}
	err := os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if goruntime.GOOS == "linux" {
		_, _ = run("systemctl", "--user", "daemon-reload")
	}
	return err
}

// GetStatus reports whether the service is installed/running.
func GetStatus(home string) Status {
	p := Path(home)
	st := Status{Path: p}
	if _, err := os.Stat(p); err == nil {
		st.Installed = true
	}
	switch goruntime.GOOS {
	case "darwin":
		out, err := run("launchctl", "print", guiDomain()+"/"+Label)
		if err != nil {
			st.Detail = "not loaded"
			return st
		}
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "state = ") {
				st.Detail = strings.TrimPrefix(line, "state = ")
				st.Running = st.Detail == "running"
			}
			if strings.HasPrefix(line, "pid = ") && st.Running {
				st.Detail += " (pid " + strings.TrimPrefix(line, "pid = ") + ")"
			}
		}
	case "linux":
		if _, err := exec.LookPath("systemctl"); err != nil {
			st.Detail = "systemctl not found"
			return st
		}
		out, _ := run("systemctl", "--user", "is-active", UnitName)
		st.Detail = out
		st.Running = out == "active"
	default:
		st.Detail = "unsupported OS"
	}
	return st
}

// Restart restarts a running service (after `tally update`).
func Restart() error {
	switch goruntime.GOOS {
	case "darwin":
		if out, err := run("launchctl", "kickstart", "-k", guiDomain()+"/"+Label); err != nil {
			return fmt.Errorf("launchctl kickstart: %s", out)
		}
		return nil
	case "linux":
		if out, err := run("systemctl", "--user", "restart", UnitName); err != nil {
			return fmt.Errorf("systemctl --user restart: %s", out)
		}
		return nil
	}
	return fmt.Errorf("not supported on %s", goruntime.GOOS)
}
