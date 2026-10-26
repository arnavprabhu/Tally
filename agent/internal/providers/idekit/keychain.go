package idekit

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// ErrKeychainNotAllowed is returned when a Keychain read would be needed but the
// run is non-interactive (daemon) — we never risk a SecurityAgent prompt there.
var ErrKeychainNotAllowed = errors.New("keychain access only in interactive `tally sync` runs")

// KeychainAllowed reports whether a Keychain read may happen in this run:
// interactive, macOS, and not disabled with option keychain=off.
func KeychainAllowed(env *core.Env) bool {
	if env == nil || !env.Interactive || GOOS(env) != "darwin" {
		return false
	}
	return !strings.EqualFold(Opt(env, "keychain"), "off")
}

var acctRE = regexp.MustCompile(`"acct"<blob>="([^"]*)"`)

// KeychainItem reads a generic ("generic") or internet ("internet") password via
// /usr/bin/security. Attribute lookup never prompts; the secret read may prompt
// once (user chooses "Always Allow"), which is why this is interactive-only.
func KeychainItem(ctx context.Context, env *core.Env, kind, service, account string) (acct, secret string, err error) {
	if !KeychainAllowed(env) {
		return "", "", ErrKeychainNotAllowed
	}
	cmd := "find-generic-password"
	if kind == "internet" {
		cmd = "find-internet-password"
	}
	args := []string{cmd, "-s", service}
	if account != "" {
		args = append(args, "-a", account)
	}
	attrs, err := RunCommand(ctx, 5*time.Second, "/usr/bin/security", args)
	if err != nil {
		return "", "", errors.New("keychain item not found")
	}
	if m := acctRE.FindStringSubmatch(attrs); m != nil {
		acct = m[1]
	}
	if account == "" && acct != "" {
		args = append(args, "-a", acct)
	}
	out, err := RunCommand(ctx, 60*time.Second, "/usr/bin/security", append(args, "-w"))
	if err != nil {
		return acct, "", errors.New("keychain read denied or failed")
	}
	return acct, strings.TrimRight(out, "\r\n"), nil
}
