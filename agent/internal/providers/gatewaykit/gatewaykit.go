// Package gatewaykit holds the small shared helpers used by the API-gateway /
// AI-API / misc-service providers (ElevenLabs, LiteLLM, Poe, ...). Each provider
// package is a thin port of the matching CodexBar plugin: it declares its Info and
// a Fetch func; gatewaykit supplies the Provider plumbing, HTTP client, JSON
// helpers and Result builder.
//
// Conventions (documented in agent/docs/providers/gateways.md):
//   - Quota windows → core.Limit with UsedPercent (+Used/Limit when absolute).
//   - Pure balances (remaining credit, no known total) → core.Limit with Used=nil,
//     Limit=<remaining balance>, Window "credits".
//   - Spend/usage totals → hour-bucketed UsageEvents; Result.Replace=true because
//     every event is the absolute total for its (model, hour) bucket. Period-to-date
//     totals (e.g. "this month") are booked at the period's first hour (UTC).
//   - Tokens reported only as an unsplit total are booked as Input.
package gatewaykit

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

// FetchFunc collects one provider's data.
type FetchFunc func(ctx context.Context, env *core.Env, r *Result) error

// Provider implements core.Provider for a FetchFunc.
type Provider struct {
	Meta core.Info
	// DetectFn overrides the default Detect (key configured).
	DetectFn func(env *core.Env) bool
	Fetch    FetchFunc
}

func (p *Provider) Info() core.Info { return p.Meta }

func (p *Provider) Detect(env *core.Env) bool {
	if p.DetectFn != nil {
		return p.DetectFn(env)
	}
	return env != nil && strings.TrimSpace(env.APIKey()) != ""
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	r := NewResult(p.Meta.ID, env)
	err := p.Fetch(ctx, env, r)
	return r.Done(), err
}

// Register registers a gatewaykit provider (call from init()).
func Register(p *Provider) { core.Register(p) }

// APIKeyKinds is the Kinds slice for API-key providers.
var APIKeyKinds = []core.Kind{core.KindAPIKey}

/* ───────── settings ───────── */

// Setting returns env.Options[opt] (if non-empty) else the first non-empty env var.
func Setting(env *core.Env, opt string, envVars ...string) string {
	if env != nil && env.Options != nil {
		if v := strings.TrimSpace(env.Options[opt]); v != "" {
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

// BaseURL returns the API base of a vendor (SaaS) provider, without trailing slashes:
// def, or the options.base_url / envVars override. The override receives the
// provider's key/cookie, so it must stay on def's domain over https (or be an exact
// loopback host — local proxies, tests); anything else is an error and no request is
// made. A hijacked env var or config entry must not become a credential-exfil primitive.
func BaseURL(env *core.Env, def string, envVars ...string) (string, error) {
	b := Setting(env, "base_url", envVars...)
	if b == "" {
		return strings.TrimRight(def, "/"), nil
	}
	if err := safehttp.CheckOverride(b, def); err != nil {
		return "", fmt.Errorf("base_url override: %w", err)
	}
	return strings.TrimRight(b, "/"), nil
}

// SelfHostedURL returns the base URL of a self-hosted provider (LiteLLM, LLM Proxy,
// Bifrost, sub2api, a self-hosted Aixy, local daemons): Setting(env, "base_url",
// envVars...) or def, without trailing slashes. There is no vendor host to pin: the
// configured URL is the user's own server and the key is that server's key.
func SelfHostedURL(env *core.Env, def string, envVars ...string) string {
	b := Setting(env, "base_url", envVars...)
	if b == "" {
		b = def
	}
	return strings.TrimRight(b, "/")
}

// Key returns the trimmed configured key.
func Key(env *core.Env) string {
	if env == nil {
		return ""
	}
	return strings.TrimSpace(env.APIKey())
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

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999Z07",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02",
}

// ParseTime parses ISO-8601-ish strings (and the Postgres "…+00" form).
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

// TimePtr returns &t, or nil for zero t.
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}

// ParseTimePtr parses s and returns a pointer, nil if unparseable.
func ParseTimePtr(s string) *time.Time {
	if t, ok := ParseTime(s); ok {
		return &t
	}
	return nil
}

// UnixTime converts seconds / millis / micros since epoch heuristically.
func UnixTime(v float64) time.Time {
	switch {
	case v > 1e14:
		return time.UnixMicro(int64(v)).UTC()
	case v > 1e12:
		return time.UnixMilli(int64(v)).UTC()
	default:
		return time.Unix(int64(v), 0).UTC()
	}
}

/* ───────── result builder ───────── */

type bucketKey struct {
	model, project, source string
	hour                   time.Time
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

// SetAccount sets the account. rawID is hashed via core.AccountKey.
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

// SetKeyAccount identifies the account by the (hashed) key itself, labelled with
// a masked suffix — for APIs that do not report any account identity.
func (r *Result) SetKeyAccount(key, plan, billing string) {
	r.SetAccount(r.ID+":key:"+strings.TrimSpace(key), "API key "+MaskKey(key), plan, billing)
}

// AccountKey returns the current account key.
func (r *Result) AccountKey() string { return r.Account.AccountKey }

// AddLimit appends a fully specified limit (Provider/AccountKey filled in).
func (r *Result) AddLimit(l core.Limit) {
	l.Provider = r.ID
	l.AccountKey = r.Account.AccountKey
	if l.UsedPercent != nil {
		p := *l.UsedPercent
		if p < 0 {
			p = 0
		}
		l.UsedPercent = &p
	}
	r.limits = append(r.limits, l)
}

// Limits returns the limits added so far.
func (r *Result) Limits() []core.Limit { return r.limits }

// Window adds a used/limit window; used_percent is computed when limit>0.
func (r *Result) Window(window, label string, used, limit float64, unit string, resets *time.Time) {
	l := core.Limit{Window: window, Label: label, Used: core.F64(used), Limit: core.F64(limit), Unit: unit, ResetsAt: resets}
	if limit > 0 {
		l.UsedPercent = core.F64(used / limit * 100)
	}
	r.AddLimit(l)
}

// Percent adds a percent-only window.
func (r *Result) Percent(window, label string, pct float64, resets *time.Time) {
	r.AddLimit(core.Limit{Window: window, Label: label, UsedPercent: core.F64(pct), Unit: "percent", ResetsAt: resets})
}

// Balance adds a remaining-balance limit (Used=nil, Limit=remaining).
func (r *Result) Balance(window, label string, remaining float64, unit string) {
	r.AddLimit(core.Limit{Window: window, Label: label, Limit: core.F64(remaining), Unit: unit})
}

// Event books usage into the (model, hour) bucket at t; amounts accumulate.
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
		res.Limits[i].AccountKey = r.Account.AccountKey
	}
	res.Replace = len(res.Events) > 0
	return res
}
