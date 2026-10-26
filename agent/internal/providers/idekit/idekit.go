// Package idekit holds shared helpers for the IDE / subscription coding-tool
// providers (Cursor, Windsurf, Zed, JetBrains, ...). Each provider package ports
// the matching CodexBar integration; idekit supplies the core.Provider plumbing,
// HTTP/JSON helpers, read-only SQLite access, JWT/value coercion, credential
// (cookie / cURL / bearer) normalisation, a tiny protobuf reader and Limit builders.
//
// Conventions (see agent/docs/providers/ide.md):
//   - Quota windows → core.Limit with UsedPercent (+Used/Limit when absolute).
//   - Never refresh tokens, never write to the tool's files, never touch the
//     macOS Keychain unless env.Interactive (and then only where documented).
//   - Credentials the user pastes come from env.APIKey() (`tally keys set <id>`).
package idekit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// ErrNoCredential is returned by Collect when nothing usable is configured.
var ErrNoCredential = errors.New("no credential configured")

// Provider implements core.Provider from plain funcs.
type Provider struct {
	Meta      core.Info
	DetectFn  func(env *core.Env) bool
	CollectFn func(ctx context.Context, env *core.Env) (*core.Result, error)
}

func (p *Provider) Info() core.Info { return p.Meta }

func (p *Provider) Detect(env *core.Env) bool {
	if env == nil {
		return false
	}
	if p.DetectFn != nil {
		return p.DetectFn(env)
	}
	return HasKey(env)
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	return p.CollectFn(ctx, env)
}

// HasKey reports whether a user-supplied credential is configured.
func HasKey(env *core.Env) bool { return env != nil && strings.TrimSpace(env.APIKey()) != "" }

// Key returns the trimmed user-supplied credential.
func Key(env *core.Env) string {
	if env == nil {
		return ""
	}
	return strings.TrimSpace(env.APIKey())
}

// Opt returns a per-provider option (config first, then the given env vars).
func Opt(env *core.Env, name string, envVars ...string) string {
	if env != nil && env.Options != nil {
		if v := strings.TrimSpace(env.Options[name]); v != "" {
			return v
		}
	}
	for _, k := range envVars {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Logf logs through env.Logf when set.
func Logf(env *core.Env, format string, args ...any) {
	if env != nil && env.Logf != nil {
		env.Logf(format, args...)
	}
}

// Now returns env.Now or time.Now().
func Now(env *core.Env) time.Time {
	if env != nil && !env.Now.IsZero() {
		return env.Now
	}
	return time.Now()
}

// Home returns the user home directory.
func Home(env *core.Env) string {
	if env != nil && env.Home != "" {
		return env.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// GOOS returns env.OS (falls back to "darwin"-agnostic detection via path checks).
func GOOS(env *core.Env) string {
	if env != nil && env.OS != "" {
		return env.OS
	}
	return runtimeGOOS
}

// ConfigHome returns $XDG_CONFIG_HOME (absolute) or ~/.config.
func ConfigHome(env *core.Env) string {
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return x
	}
	return filepath.Join(Home(env), ".config")
}

// DataHome returns $XDG_DATA_HOME (absolute) or ~/.local/share.
func DataHome(env *core.Env) string {
	if x := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(x) {
		return x
	}
	return filepath.Join(Home(env), ".local", "share")
}

// AppSupport returns the per-OS application data directory for an app that
// lives in "~/Library/Application Support/<name>" on macOS and
// "$XDG_CONFIG_HOME/<name>" on Linux.
func AppSupport(env *core.Env, name string) string {
	if GOOS(env) == "darwin" {
		return filepath.Join(Home(env), "Library", "Application Support", name)
	}
	return filepath.Join(ConfigHome(env), name)
}

// Exists reports whether a path exists.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// AnyExists reports whether any path exists.
func AnyExists(paths ...string) bool {
	for _, p := range paths {
		if p != "" && Exists(p) {
			return true
		}
	}
	return false
}

/* ───────── results ───────── */

// Builder accumulates a Result for one provider.
type Builder struct {
	Provider   string
	AccountKey string
	R          *core.Result
}

// NewBuilder returns an empty builder.
func NewBuilder(provider string) *Builder {
	return &Builder{Provider: provider, R: &core.Result{}}
}

// Account sets/records the account. rawID is hashed via core.AccountKey (falls back to label).
func (b *Builder) Account(rawID, label, plan, billing string, price *float64) *Builder {
	if strings.TrimSpace(rawID) == "" {
		rawID = label
	}
	b.AccountKey = core.AccountKey(rawID)
	if billing == "" {
		billing = core.BillingUnknown
	}
	b.R.Accounts = append(b.R.Accounts, core.Account{
		Provider:       b.Provider,
		AccountKey:     b.AccountKey,
		Label:          strings.TrimSpace(label),
		PlanName:       strings.TrimSpace(plan),
		BillingMode:    billing,
		PlanMonthlyUSD: price,
	})
	return b
}

// Pct adds a percent window.
func (b *Builder) Pct(window, label string, pct float64, reset *time.Time) *Builder {
	b.R.Limits = append(b.R.Limits, PctLimit(b.Provider, b.AccountKey, window, label, pct, reset))
	return b
}

// Amount adds an absolute window (percent derived when limit > 0).
func (b *Builder) Amount(window, label, unit string, used, limit float64, reset *time.Time) *Builder {
	b.R.Limits = append(b.R.Limits, AmountLimit(b.Provider, b.AccountKey, window, label, unit, used, limit, reset))
	return b
}

// Balance adds a remaining-balance window (no known total): Used=nil, Limit=remaining.
func (b *Builder) Balance(window, label, unit string, remaining float64, reset *time.Time) *Builder {
	b.R.Limits = append(b.R.Limits, core.Limit{
		Provider: b.Provider, AccountKey: b.AccountKey, Window: window, Label: label,
		Limit: core.F64(remaining), Unit: unit, ResetsAt: reset,
	})
	return b
}

// Counter adds a used-only window (no known limit).
func (b *Builder) Counter(window, label, unit string, used float64, reset *time.Time) *Builder {
	b.R.Limits = append(b.R.Limits, core.Limit{
		Provider: b.Provider, AccountKey: b.AccountKey, Window: window, Label: label,
		Used: core.F64(used), Unit: unit, ResetsAt: reset,
	})
	return b
}

// Result returns the built result.
func (b *Builder) Result() *core.Result { return b.R }

// Clamp clamps a percent into [0,100].
func Clamp(p float64) float64 {
	if p != p { // NaN
		return 0
	}
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// PctLimit builds a percent limit.
func PctLimit(provider, acct, window, label string, pct float64, reset *time.Time) core.Limit {
	return core.Limit{
		Provider: provider, AccountKey: acct, Window: window, Label: label,
		UsedPercent: core.F64(Clamp(pct)), Unit: "percent", ResetsAt: reset,
	}
}

// AmountLimit builds an absolute limit; UsedPercent is derived when limit > 0.
func AmountLimit(provider, acct, window, label, unit string, used, limit float64, reset *time.Time) core.Limit {
	l := core.Limit{
		Provider: provider, AccountKey: acct, Window: window, Label: label,
		Used: core.F64(used), Limit: core.F64(limit), Unit: unit, ResetsAt: reset,
	}
	if limit > 0 {
		l.UsedPercent = core.F64(Clamp(used / limit * 100))
	}
	return l
}

// Price returns a pointer to a plan price, nil when <= 0.
func Price(v float64) *float64 {
	if v <= 0 {
		return nil
	}
	return core.F64(v)
}

// TitleCase turns "pro_plus" / "pro-plus" into "Pro Plus".
func TitleCase(s string) string {
	s = strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSpace(s))
	parts := strings.Fields(s)
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
	}
	return strings.Join(parts, " ")
}

// Errf wraps an error with the provider name.
func Errf(provider, format string, args ...any) error {
	return fmt.Errorf(provider+": "+format, args...)
}

// TimePtr returns &t or nil for zero.
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
