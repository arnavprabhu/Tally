// Package apikit holds the shared plumbing for the LLM-API-platform providers
// (OpenRouter, DeepSeek, Moonshot, z.ai, MiniMax, ...). Each provider package is a
// thin port of the matching CodexBar integration: it declares its core.Info and a
// Fetch func; apikit supplies the core.Provider glue, an HTTP client with
// timeouts and secret-free errors, dynamic-JSON / money helpers and a Result
// builder.
//
// Conventions (documented in agent/docs/providers/llmapis.md):
//   - Quota windows → core.Limit with UsedPercent (+Used/Limit when absolute).
//     Window names: "session" (5-hour), "weekly", "monthly", "daily", "credits".
//   - Pure balances (remaining credit, total unknown) → core.Limit with
//     Used=nil, Limit=<remaining>, Window "credits"/"balance", Unit "usd".
//     Non-USD balances are converted with apikit.ToUSD and the native amount
//     is kept in the label.
//   - Spend/usage history → hour-bucketed UsageEvents and Result.Replace=true:
//     every event is the absolute total for its (model, hour) bucket. Daily
//     totals are booked at 00:00 UTC of the day, period-to-date totals at the
//     first hour of the period.
//   - Account identity: email/org when the API reports one, else the hashed key
//     (core.AccountKey(id+":key:"+key)) labelled "key …abcd". Keys never leave
//     the machine.
package apikit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// FetchFunc collects one provider's data into r.
type FetchFunc func(ctx context.Context, env *core.Env, r *Result) error

// Provider implements core.Provider around a FetchFunc.
type Provider struct {
	Meta core.Info
	// DetectFn overrides the default Detect (a key is configured).
	DetectFn func(env *core.Env) bool
	Fetch    FetchFunc
}

func (p *Provider) Info() core.Info { return p.Meta }

func (p *Provider) Detect(env *core.Env) bool {
	if p.DetectFn != nil {
		return p.DetectFn(env)
	}
	return Key(env) != ""
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	r := NewResult(p.Meta.ID, env)
	err := p.Fetch(ctx, env, r)
	return r.Done(), err
}

// Register registers p with the core registry (call from init()).
func Register(p *Provider) { core.Register(p) }

// APIKeyKinds is the Kinds slice for plain API-key providers.
var APIKeyKinds = []core.Kind{core.KindAPIKey}

/* ───────── settings ───────── */

// Setting returns env.Options[opt] when non-empty, else the first non-empty env var.
func Setting(env *core.Env, opt string, envVars ...string) string {
	if env != nil && env.Options != nil && opt != "" {
		if v := Clean(env.Options[opt]); v != "" {
			return v
		}
	}
	for _, k := range envVars {
		if v := Clean(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Clean trims whitespace and one level of surrounding quotes.
func Clean(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// Key returns the trimmed configured key (config first, then Info.EnvKeys — resolved by the runtime).
func Key(env *core.Env) string {
	if env == nil {
		return ""
	}
	return Clean(env.APIKey())
}

// RequireKey returns the configured key or a setup error.
func RequireKey(env *core.Env, id string) (string, error) {
	if k := Key(env); k != "" {
		return k, nil
	}
	return "", fmt.Errorf("%s: no credential configured — run `tally keys set %s`", id, id)
}

// MaskKey returns "…abcd" (last 4 chars) for labels. Never returns the whole key.
func MaskKey(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		return "…"
	}
	return "…" + key[len(key)-4:]
}

// Home returns env.Home or the user home dir.
func Home(env *core.Env) string {
	if env != nil && env.Home != "" {
		return env.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// ExpandHome expands a leading ~/ using Home(env).
func ExpandHome(env *core.Env, p string) string {
	if p == "~" {
		return Home(env)
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(Home(env), p[2:])
	}
	return p
}

// Logf logs through env.Logf when set. Never pass secrets.
func Logf(env *core.Env, format string, args ...any) {
	if env != nil && env.Logf != nil {
		env.Logf(format, args...)
	}
}

/* ───────── time helpers ───────── */

// MonthStart returns the first instant of t's month in UTC.
func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// NextMonth returns the first instant of the month after t (UTC).
func NextMonth(t time.Time) time.Time { return MonthStart(t).AddDate(0, 1, 0) }

// DayStart returns 00:00 UTC of t's day.
func DayStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// NextWeekUTC returns next Monday 00:00 UTC after t.
func NextWeekUTC(t time.Time) time.Time {
	d := DayStart(t)
	wd := (int(d.Weekday()) + 6) % 7 // Monday=0
	return d.AddDate(0, 0, 7-wd)
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999Z07",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04",
	"2006-01-02",
}

// ParseTime parses ISO-8601-ish strings (UTC assumed when no zone).
func ParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ParseTimePtr parses s and returns a pointer, nil if unparseable.
func ParseTimePtr(s string) *time.Time {
	if t, ok := ParseTime(s); ok {
		return &t
	}
	return nil
}

// TimePtr returns &t (UTC), or nil for the zero time.
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}

// UnixTime converts seconds / millis / micros since epoch heuristically.
func UnixTime(v float64) time.Time {
	switch {
	case v > 1e14:
		return time.UnixMicro(int64(v)).UTC()
	case v > 1e11:
		return time.UnixMilli(int64(v)).UTC()
	default:
		return time.Unix(int64(v), 0).UTC()
	}
}

// AnyTime parses a JSON value that is either an epoch number/string or an ISO string.
func AnyTime(v any) *time.Time {
	if n, ok := Num(v); ok {
		if n > 1e9 {
			t := UnixTime(n)
			return &t
		}
		return nil
	}
	if s, ok := v.(string); ok {
		return ParseTimePtr(s)
	}
	return nil
}

/* ───────── result builder ───────── */

type bucketKey struct {
	model, source string
	hour          time.Time
}

// Result accumulates an account, limits and hour-bucketed events.
type Result struct {
	ID      string
	Env     *core.Env
	Account core.Account
	limits  []core.Limit
	buckets map[bucketKey]*core.UsageEvent
	hasAcct bool
}

// NewResult creates an empty builder for provider id.
func NewResult(id string, env *core.Env) *Result {
	return &Result{ID: id, Env: env, buckets: map[bucketKey]*core.UsageEvent{},
		Account: core.Account{Provider: id, BillingMode: core.BillingUnknown}}
}

// Now returns env.Now (or time.Now) in UTC.
func (r *Result) Now() time.Time {
	if r.Env != nil && !r.Env.Now.IsZero() {
		return r.Env.Now.UTC()
	}
	return time.Now().UTC()
}

// Since returns env.Since (or now-90d) in UTC.
func (r *Result) Since() time.Time {
	if r.Env != nil && !r.Env.Since.IsZero() {
		return r.Env.Since.UTC()
	}
	return r.Now().AddDate(0, 0, -90)
}

// SetAccount sets the account; rawID is hashed via core.AccountKey.
func (r *Result) SetAccount(rawID, label, plan, billing string) {
	r.Account = core.Account{
		Provider:    r.ID,
		AccountKey:  core.AccountKey(rawID),
		Label:       strings.TrimSpace(label),
		PlanName:    strings.TrimSpace(plan),
		BillingMode: billing,
	}
	r.hasAcct = true
}

// SetKeyAccount identifies the account by the hashed key itself, labelled with
// a masked suffix — for APIs that do not report any account identity.
func (r *Result) SetKeyAccount(key, plan, billing string) {
	r.SetAccount(r.ID+":key:"+strings.TrimSpace(key), "key "+MaskKey(key), plan, billing)
}

// SetPlan updates the plan name (and optional monthly price) of the current account.
func (r *Result) SetPlan(plan string, monthlyUSD float64) {
	if p := strings.TrimSpace(plan); p != "" {
		r.Account.PlanName = p
	}
	if monthlyUSD > 0 {
		r.Account.PlanMonthlyUSD = core.F64(monthlyUSD)
	}
}

// AccountKey returns the current account key.
func (r *Result) AccountKey() string { return r.Account.AccountKey }

// Limits returns the limits added so far (for tests).
func (r *Result) Limits() []core.Limit { return r.limits }

// AddLimit appends a limit (Provider/AccountKey are filled in by Done).
func (r *Result) AddLimit(l core.Limit) {
	l.Provider = r.ID
	if l.UsedPercent != nil {
		p := *l.UsedPercent
		if p < 0 {
			p = 0
		}
		l.UsedPercent = &p
	}
	r.limits = append(r.limits, l)
}

// Window adds a used/limit window; used_percent is computed when limit>0.
func (r *Result) Window(window, label string, used, limit float64, unit string, resets *time.Time) {
	l := core.Limit{Window: window, Label: label, Used: core.F64(used), Limit: core.F64(limit), Unit: unit, ResetsAt: resets}
	if limit > 0 {
		l.UsedPercent = core.F64(Clamp(used/limit*100, 0, 100))
	}
	r.AddLimit(l)
}

// Percent adds a percent-only window.
func (r *Result) Percent(window, label string, pct float64, resets *time.Time) {
	r.AddLimit(core.Limit{Window: window, Label: label, UsedPercent: core.F64(Clamp(pct, 0, 100)), Unit: "percent", ResetsAt: resets})
}

// Balance adds a remaining-balance limit (Used=nil, Limit=remaining).
func (r *Result) Balance(window, label string, remaining float64, unit string) {
	r.AddLimit(core.Limit{Window: window, Label: label, Limit: core.F64(remaining), Unit: unit})
}

// Event books usage into the (model, hour) bucket containing t; amounts accumulate.
func (r *Result) Event(model string, t time.Time, tok core.Tokens, requests int, cost float64, source string) {
	hour := t.UTC().Truncate(time.Hour)
	k := bucketKey{model: model, source: source, hour: hour}
	ev := r.buckets[k]
	if ev == nil {
		ev = &core.UsageEvent{Provider: r.ID, Model: model, Time: hour, Source: source}
		r.buckets[k] = ev
	}
	ev.Tokens.Add(tok)
	ev.Requests += requests
	ev.CostUSD += cost
}

// EventCount returns the number of buckets.
func (r *Result) EventCount() int { return len(r.buckets) }

// Done builds the core.Result.
func (r *Result) Done() *core.Result {
	res := &core.Result{Limits: r.limits}
	if r.hasAcct {
		res.Accounts = []core.Account{r.Account}
	}
	for _, ev := range r.buckets {
		e := *ev
		e.AccountKey = r.Account.AccountKey
		res.Events = append(res.Events, e)
	}
	sort.Slice(res.Events, func(i, j int) bool {
		a, b := res.Events[i], res.Events[j]
		if !a.Time.Equal(b.Time) {
			return a.Time.Before(b.Time)
		}
		return a.Model < b.Model
	})
	for i := range res.Limits {
		res.Limits[i].Provider = r.ID
		res.Limits[i].AccountKey = r.Account.AccountKey
	}
	res.Replace = len(res.Events) > 0
	return res
}

// Clamp bounds v to [lo, hi].
func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// WindowName maps a window length in minutes to a Tally window id.
func WindowName(minutes int) string {
	switch {
	case minutes <= 0:
		return ""
	case minutes == 300:
		return "session"
	case minutes == 1440:
		return "daily"
	case minutes == 10080:
		return "weekly"
	case minutes >= 40320 && minutes <= 44640:
		return "monthly"
	case minutes%1440 == 0:
		return fmt.Sprintf("%dd", minutes/1440)
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

// WindowLabel is a human label for a window length in minutes.
func WindowLabel(minutes int) string {
	switch {
	case minutes == 300:
		return "5-hour"
	case minutes == 1440:
		return "Daily"
	case minutes == 10080:
		return "Weekly"
	case minutes >= 40320 && minutes <= 44640:
		return "Monthly"
	case minutes > 0 && minutes%1440 == 0:
		return fmt.Sprintf("%d-day", minutes/1440)
	case minutes > 0 && minutes%60 == 0:
		return fmt.Sprintf("%d-hour", minutes/60)
	case minutes > 0:
		return fmt.Sprintf("%d-minute", minutes)
	}
	return ""
}
