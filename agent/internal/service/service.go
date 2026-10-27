// Package service installs the agent as a background service that starts on its own
// and keeps running whether or not the machine is linked yet (`tally daemon` idles
// until `tally login`, then syncs within seconds):
//
//   - macOS: a launchd LaunchAgent (gui/<uid> domain, falling back to user/<uid> over
//     SSH where no GUI session exists).
//   - Linux, regular user: a systemd --user unit; lingering is enabled when allowed so it
//     also runs at boot without a login session.
//   - Linux, root with systemd: a system unit (servers, VMs).
//   - Linux without a usable systemd (containers, WSL, minimal hosts): an @reboot crontab
//     entry plus a detached daemon started right away.
//
// The daemon's single-instance lock makes overlapping launches harmless.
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
	"syscall"
	"time"
	"unicode"
)

// Label is the launchd label. It is a var so end-to-end tests can build a binary with
// -ldflags "-X .../service.Label=com.tally.agent.e2e" that never touches a real install.
var Label = "com.tally.agent"

const (
	UnitName   = "tally.service"
	cronMarker = "# tally-agent"
	systemUnit = "/etc/systemd/system/" + UnitName
)

// Mode is how the daemon is supervised.
type Mode string

const (
	ModeLaunchd     Mode = "launchd"
	ModeSystemdUser Mode = "systemd-user"
	ModeSystemd     Mode = "systemd-system"
	ModeCron        Mode = "cron"
	ModeNone        Mode = ""
)

// Spec describes what to install.
type Spec struct {
	Executable string // absolute path to the tally binary
	StateDir   string // logs go to <StateDir>/agent.log; daemon.lock lives here
	Home       string
	Env        map[string]string // extra environment (PATH, TALLY_CONFIG_DIR, ...)
}

// Status is a human summary.
type Status struct {
	Installed bool
	Running   bool
	Mode      Mode
	Path      string
	Detail    string
}

// validate refuses paths/env containing control characters: a newline in a unit
// file, plist or crontab line would let an inherited env var inject directives.
func (s Spec) validate() error {
	bad := func(v string) bool { return strings.ContainsFunc(v, unicode.IsControl) }
	if bad(s.Executable) || bad(s.StateDir) || bad(s.Home) {
		return errors.New("service paths contain control characters; refusing to write a service definition")
	}
	for k, v := range s.Env {
		if bad(k) || bad(v) {
			return fmt.Errorf("environment variable %q contains control characters; unset it and retry", k)
		}
	}
	return nil
}

func (s Spec) logPath() string { return filepath.Join(s.StateDir, "agent.log") }

// EnsureLogFile creates the log (0600) if missing and tightens an existing one to 0600.
// launchd/cron/systemd create StandardOutPath/append: targets under the default umask
// (0644), and older installs left it that way; agent.log is private like the rest of
// the state dir.
func EnsureLogFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Chmod(0o600)
}

// Path returns the unit/plist path a fresh install would use.
func Path(home string) string {
	if goruntime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", Label+".plist")
	}
	if os.Geteuid() == 0 && systemdBooted() {
		return systemUnit
	}
	return userUnitPath(home)
}

func userUnitPath(home string) string {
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
	log := s.logPath()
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
func SystemdUnit(s Spec) string { return systemdUnit(s, false) }

// SystemdSystemUnit renders the root/system variant (starts at boot).
func SystemdSystemUnit(s Spec) string { return systemdUnit(s, true) }

func systemdUnit(s Spec, system bool) string {
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=Tally AI usage agent\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\n")
	b.WriteString("ExecStart=" + systemdQuote(s.Executable) + " daemon\n")
	b.WriteString("Restart=always\nRestartSec=30\nNice=10\n")
	env := map[string]string{}
	for k, v := range s.Env {
		env[k] = v
	}
	if system && s.Home != "" {
		env["HOME"] = s.Home
	}
	for _, k := range sortedKeys(env) {
		b.WriteString("Environment=" + systemdQuote(k+"="+env[k]) + "\n")
	}
	target := "default.target"
	if system {
		target = "multi-user.target"
	}
	// append: paths can't be quoted; a path with control characters (a newline would
	// inject a directive) falls back to the journal instead.
	if lp := s.logPath(); !strings.ContainsFunc(lp, unicode.IsControl) {
		lp = strings.ReplaceAll(lp, "%", "%%")
		b.WriteString("StandardOutput=append:" + lp + "\nStandardError=append:" + lp + "\n")
	}
	b.WriteString("\n[Install]\nWantedBy=" + target + "\n")
	return b.String()
}

// CronLine renders the @reboot crontab entry used when systemd is unavailable.
func CronLine(s Spec) string {
	var b strings.Builder
	b.WriteString("@reboot env")
	for _, k := range sortedKeys(s.Env) {
		b.WriteString(" " + shQuote(k+"="+s.Env[k]))
	}
	b.WriteString(" " + shQuote(s.Executable) + " daemon >> " + shQuote(s.logPath()) + " 2>&1 " + cronMarker)
	// cron turns an unescaped % into a newline (even inside quotes).
	return strings.ReplaceAll(b.String(), "%", `\%`)
}

// systemdQuote renders one ExecStart/Environment word: % is escaped (systemd expands
// %-specifiers), and anything with whitespace, quotes, backslashes or control
// characters is double-quoted with C escapes, so a newline can never end the line.
func systemdQuote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if !strings.ContainsAny(s, " \t\"'\\") && !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	return strconv.Quote(s)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

/* ───────── command helpers ───────── */

// userBusEnv points systemctl --user at the user manager when the session didn't
// export it (su, sudo -u, cron, some SSH setups).
func userBusEnv() []string {
	env := os.Environ()
	if os.Getenv("XDG_RUNTIME_DIR") != "" {
		return env
	}
	dir := "/run/user/" + strconv.Itoa(os.Getuid())
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		env = append(env, "XDG_RUNTIME_DIR="+dir)
		if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
			env = append(env, "DBUS_SESSION_BUS_ADDRESS=unix:path="+dir+"/bus")
		}
	}
	return env
}

func runEnv(env []string, stdin string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if env != nil {
		cmd.Env = env
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func run(name string, args ...string) (string, error) { return runEnv(nil, "", name, args...) }

func userctl(args ...string) (string, error) {
	return runEnv(userBusEnv(), "", "systemctl", append([]string{"--user"}, args...)...)
}

func sysctl(args ...string) (string, error) { return run("systemctl", args...) }

func have(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func systemdBooted() bool {
	fi, err := os.Stat("/run/systemd/system")
	return err == nil && fi.IsDir() && have("systemctl")
}

func userManagerReachable() bool {
	if !have("systemctl") {
		return false
	}
	_, err := userctl("show-environment")
	return err == nil
}

// linuxMode picks the supervisor for a fresh install.
func linuxMode() Mode {
	switch {
	case os.Geteuid() == 0 && systemdBooted():
		return ModeSystemd
	case userManagerReachable():
		return ModeSystemdUser
	case have("crontab"):
		return ModeCron
	}
	return ModeNone
}

func guiDomain() string  { return "gui/" + strconv.Itoa(os.Getuid()) }
func userDomain() string { return "user/" + strconv.Itoa(os.Getuid()) }

/* ───────── running daemon ───────── */

// RunningDaemonPID returns the pid holding <stateDir>/daemon.lock (0 if none).
func RunningDaemonPID(stateDir string) int {
	if stateDir == "" {
		return 0
	}
	p := filepath.Join(stateDir, "daemon.lock")
	f, err := os.OpenFile(p, os.O_RDWR, 0o600)
	if err != nil {
		return 0
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return 0
	}
	b, _ := os.ReadFile(p)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// stopDaemon asks a running daemon (whatever started it) to exit and waits briefly.
func stopDaemon(stateDir string) {
	pid := RunningDaemonPID(stateDir)
	if pid <= 1 || pid == os.Getpid() {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for i := 0; i < 50 && RunningDaemonPID(stateDir) == pid; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if RunningDaemonPID(stateDir) == pid {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// startDetached launches `tally daemon` in its own session, logging to agent.log.
func startDetached(s Spec) error {
	logf, err := os.OpenFile(s.logPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	if err := logf.Chmod(0o600); err != nil { // O_CREATE's mode doesn't apply to an existing file
		return err
	}
	cmd := exec.Command(s.Executable, "daemon")
	cmd.Env = os.Environ()
	for _, k := range sortedKeys(s.Env) {
		cmd.Env = append(cmd.Env, k+"="+s.Env[k])
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

/* ───────── crontab ───────── */

func readCrontab() (string, error) {
	out, err := run("crontab", "-l")
	if err != nil {
		if strings.Contains(strings.ToLower(out), "no crontab") {
			return "", nil
		}
		return "", fmt.Errorf("crontab -l: %s", out)
	}
	return out, nil
}

func withoutTally(tab string) []string {
	var keep []string
	for _, l := range strings.Split(tab, "\n") {
		if strings.TrimSpace(l) != "" && !strings.Contains(l, cronMarker) {
			keep = append(keep, l)
		}
	}
	return keep
}

func cronInstalled() bool {
	if !have("crontab") {
		return false
	}
	tab, err := readCrontab()
	return err == nil && strings.Contains(tab, cronMarker)
}

func writeCron(lines []string) error {
	if len(lines) == 0 {
		_, _ = run("crontab", "-r")
		return nil
	}
	if out, err := runEnv(nil, strings.Join(lines, "\n")+"\n", "crontab", "-"); err != nil {
		return fmt.Errorf("crontab: %s", out)
	}
	return nil
}

func removeCron() {
	if !cronInstalled() {
		return
	}
	if tab, err := readCrontab(); err == nil {
		_ = writeCron(withoutTally(tab))
	}
}

/* ───────── install ───────── */

// Install writes and starts the service. Re-running it is safe: the previous
// definition (in any mode) is replaced and the daemon restarted on the new binary.
// Returns lines of advice to print.
func Install(s Spec) ([]string, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.StateDir, 0o700); err != nil {
		return nil, err
	}
	// Pre-create the log 0600 so the service manager appends to it instead of creating it 0644.
	if err := EnsureLogFile(s.logPath()); err != nil {
		return nil, err
	}
	logs := "logs: " + s.logPath()
	switch goruntime.GOOS {
	case "darwin":
		return installLaunchd(s, logs)
	case "linux":
		return installLinux(s, logs)
	}
	return nil, fmt.Errorf("service install is not supported on %s — run `tally daemon` yourself", goruntime.GOOS)
}

func installLaunchd(s Spec, logs string) ([]string, error) {
	if os.Geteuid() == 0 {
		return nil, errors.New("run this as your normal user, not root/sudo (tally installs a per-user LaunchAgent)")
	}
	p := Path(s.Home)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, []byte(LaunchdPlist(s)), 0o644); err != nil {
		return nil, err
	}
	for _, d := range []string{guiDomain(), userDomain()} {
		_, _ = run("launchctl", "bootout", d+"/"+Label)
	}
	stopDaemon(s.StateDir) // a manually started daemon would block the service's copy
	var errs []string
	// gui/<uid> needs a login session; over SSH only user/<uid> exists. bootout is
	// asynchronous, so a bootstrap right after it can fail transiently: retry.
	for _, d := range []string{guiDomain(), userDomain()} {
		for attempt := 0; attempt < 4; attempt++ {
			out, err := run("launchctl", "bootstrap", d, p)
			if err == nil {
				_, _ = run("launchctl", "kickstart", d+"/"+Label)
				advice := []string{"installed " + p, logs}
				if d == userDomain() {
					advice = append(advice, "no GUI session found — loaded in the user domain; it also starts at every login")
				}
				return advice, nil
			}
			errs = append(errs, d+": "+out)
			time.Sleep(time.Duration(attempt+1) * 400 * time.Millisecond)
		}
	}
	out, err := run("launchctl", "load", "-w", p)
	if err == nil {
		return []string{"installed " + p, logs}, nil
	}
	errs = append(errs, "load: "+out)
	return nil, fmt.Errorf("launchctl could not load %s: %s", p, strings.Join(errs, "; "))
}

func installLinux(s Spec, logs string) ([]string, error) {
	mode := linuxMode()
	// Clear other modes' leftovers so exactly one supervisor remains.
	if mode != ModeCron {
		removeCron()
	}
	if mode != ModeSystemdUser && fileExists(userUnitPath(s.Home)) {
		_, _ = userctl("disable", "--now", UnitName)
		_ = os.Remove(userUnitPath(s.Home))
	}
	switch mode {
	case ModeSystemd, ModeSystemdUser:
		p, unit, ctl := systemUnit, SystemdSystemUnit(s), sysctl
		if mode == ModeSystemdUser {
			p, unit, ctl = userUnitPath(s.Home), SystemdUnit(s), userctl
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(unit), 0o644); err != nil {
			return nil, err
		}
		if out, err := ctl("daemon-reload"); err != nil {
			return nil, fmt.Errorf("systemctl daemon-reload: %s", out)
		}
		_, _ = ctl("stop", UnitName)
		stopDaemon(s.StateDir)
		if out, err := ctl("enable", "--now", UnitName); err != nil {
			return nil, fmt.Errorf("systemctl enable --now %s: %s", UnitName, out)
		}
		advice := []string{"installed " + p, logs}
		if mode == ModeSystemdUser {
			advice = append(advice, ensureLinger()...)
		}
		return advice, nil
	case ModeCron:
		tab, err := readCrontab()
		if err != nil {
			return nil, err
		}
		if err := writeCron(append(withoutTally(tab), CronLine(s))); err != nil {
			return nil, err
		}
		stopDaemon(s.StateDir)
		if err := startDetached(s); err != nil {
			return nil, fmt.Errorf("added an @reboot crontab entry, but could not start the daemon now: %w", err)
		}
		return []string{"systemd user services unavailable — added an @reboot crontab entry and started the daemon", logs}, nil
	}
	return nil, errors.New("no systemd or crontab available — keep `tally daemon` running another way (tmux, supervisord, your init system)")
}

// ensureLinger lets the user manager (and tally) run at boot without a login session.
func ensureLinger() []string {
	user := os.Getenv("USER")
	if user == "" {
		if out, err := run("id", "-un"); err == nil {
			user = out
		}
	}
	if user == "" || !have("loginctl") {
		return nil
	}
	linger := func() bool {
		out, _ := run("loginctl", "show-user", user, "--property=Linger")
		return strings.Contains(out, "Linger=yes")
	}
	if linger() {
		return nil
	}
	_, _ = run("loginctl", "--no-ask-password", "enable-linger", user)
	if linger() {
		return []string{"enabled lingering so tally also runs at boot, before you log in"}
	}
	return []string{"tally runs while you're logged in; to also run at boot/after logout: sudo loginctl enable-linger " + user}
}

/* ───────── uninstall / status / restart ───────── */

// installedMode detects how an existing install is supervised.
func installedMode(home string) (Mode, string) {
	switch goruntime.GOOS {
	case "darwin":
		p := Path(home)
		if fileExists(p) {
			return ModeLaunchd, p
		}
		return ModeNone, p
	case "linux":
		if os.Geteuid() == 0 && fileExists(systemUnit) {
			return ModeSystemd, systemUnit
		}
		if p := userUnitPath(home); fileExists(p) {
			return ModeSystemdUser, p
		}
		if cronInstalled() {
			return ModeCron, "crontab (@reboot)"
		}
	}
	return ModeNone, Path(home)
}

// Uninstall stops and removes the service in whatever mode it was installed, and
// stops any daemon still running.
func Uninstall(home, stateDir string) error {
	switch goruntime.GOOS {
	case "darwin":
		for _, d := range []string{guiDomain(), userDomain()} {
			_, _ = run("launchctl", "bootout", d+"/"+Label)
		}
		if err := os.Remove(Path(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	case "linux":
		if os.Geteuid() == 0 && fileExists(systemUnit) {
			_, _ = sysctl("disable", "--now", UnitName)
			if err := os.Remove(systemUnit); err != nil {
				return err
			}
			_, _ = sysctl("daemon-reload")
		}
		if p := userUnitPath(home); fileExists(p) {
			_, _ = userctl("disable", "--now", UnitName)
			if err := os.Remove(p); err != nil {
				return err
			}
			_, _ = userctl("daemon-reload")
		}
		removeCron()
	default:
		return fmt.Errorf("not supported on %s", goruntime.GOOS)
	}
	stopDaemon(stateDir)
	return nil
}

// GetStatus reports whether the service is installed/running.
func GetStatus(home, stateDir string) Status {
	mode, p := installedMode(home)
	st := Status{Mode: mode, Path: p, Installed: mode != ModeNone}
	pid := RunningDaemonPID(stateDir)
	switch mode {
	case ModeLaunchd:
		st.Detail = "not loaded"
		for _, d := range []string{guiDomain(), userDomain()} {
			out, err := run("launchctl", "print", d+"/"+Label)
			if err != nil {
				continue
			}
			st.Detail = "loaded"
			for _, line := range strings.Split(out, "\n") {
				// The job's own "state =" comes first; nested sections (endpoints) repeat it.
				if line = strings.TrimSpace(line); strings.HasPrefix(line, "state = ") {
					st.Detail = strings.TrimPrefix(line, "state = ")
					st.Running = st.Detail == "running"
					break
				}
			}
			break
		}
	case ModeSystemd:
		st.Detail, _ = sysctl("is-active", UnitName)
		st.Running = st.Detail == "active"
	case ModeSystemdUser:
		out, err := userctl("is-active", UnitName)
		st.Detail, st.Running = out, out == "active"
		if err != nil && out != "inactive" && out != "failed" && out != "activating" {
			st.Detail, st.Running = "user manager not reachable from this shell", pid > 0
		}
	case ModeCron:
		st.Detail, st.Running = "not running (starts at next boot)", pid > 0
	}
	if st.Running && pid > 0 {
		st.Detail = "running (pid " + strconv.Itoa(pid) + ")"
	}
	if mode == ModeNone && pid > 0 {
		st.Detail = "no service installed, but a daemon is running (pid " + strconv.Itoa(pid) + ")"
	}
	return st
}

// Restart restarts the installed service on the current binary (after `tally update`).
func Restart(s Spec) error {
	mode, _ := installedMode(s.Home)
	switch mode {
	case ModeLaunchd:
		var last string
		for _, d := range []string{guiDomain(), userDomain()} {
			out, err := run("launchctl", "kickstart", "-k", d+"/"+Label)
			if err == nil {
				return nil
			}
			last = out
		}
		return fmt.Errorf("launchctl kickstart: %s", last)
	case ModeSystemd:
		if out, err := sysctl("restart", UnitName); err != nil {
			return fmt.Errorf("systemctl restart: %s", out)
		}
		return nil
	case ModeSystemdUser:
		if out, err := userctl("restart", UnitName); err != nil {
			return fmt.Errorf("systemctl --user restart: %s", out)
		}
		return nil
	case ModeCron:
		stopDaemon(s.StateDir)
		return startDetached(s)
	}
	return errors.New("no background service installed")
}
