// Package core is the CONTRACT between the agent runtime and provider plugins.
// See /SPEC.md. Change only with lead approval.
package core

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Kind describes how a provider gets its data.
type Kind string

const (
	KindLocalLogs Kind = "local_logs" // parses files the tool writes on disk (Claude Code, Codex, ...)
	KindLocalAuth Kind = "local_auth" // uses credentials a CLI already stored on disk to call the vendor API (plan limits)
	KindAPIKey    Kind = "api_key"    // user supplies an API/admin key via `tally keys set <id>` or env var
)

// Source values for UsageEvent / bucket rows (mirror server `usage_hourly.source`).
const (
	SourceLocalLog    = "local_log"    // tokens from local logs; cost = API-equivalent estimate
	SourceBillingAPI  = "billing_api"  // actual billed $ reported by the vendor billing API
	SourceProviderAPI = "provider_api" // usage numbers reported by vendor API (not necessarily billed)
)

// Billing modes (mirror server `provider_accounts.billing_mode`).
const (
	BillingSubscription = "subscription"
	BillingAPI          = "api"
	BillingFree         = "free"
	BillingUnknown      = "unknown"
)

// Info is static metadata about a provider.
type Info struct {
	ID          string   // lowercase slug, e.g. "claude"
	Name        string   // display name, e.g. "Claude Code"
	Kinds       []Kind   // one or more
	EnvKeys     []string // env vars that can hold an API key (KindAPIKey), e.g. ["OPENROUTER_API_KEY"]
	DefaultOn   bool     // enabled by default when detected (local providers: true; API-key: true once a key exists)
	Description string   // one line shown in `tally providers`
	Docs        string   // one line: where data comes from / how to set up
	// Rescan is bumped when Collect starts reading data it used to miss (a new log
	// location, say). An installed agent that last ran the provider at a lower Rescan
	// re-reads the whole first-run lookback window once, so that data is backfilled
	// instead of only showing up from the next sync on.
	Rescan int
}

// Provider is implemented by every integration.
type Provider interface {
	Info() Info
	// Detect reports whether this provider has anything to collect on this machine
	// (tool installed / logs exist / key configured). Must be fast (<50ms) and side-effect free.
	Detect(env *Env) bool
	// Collect gathers everything since the provider's own last cursor. Returning partial
	// results together with an error is allowed (the runtime uploads what it got).
	Collect(ctx context.Context, env *Env) (*Result, error)
}

// Account identifies one login/billing account at a provider.
type Account struct {
	Provider       string   `json:"provider"`
	AccountKey     string   `json:"account_key"` // use core.AccountKey(rawID); "" when unknown
	Label          string   `json:"label"`       // email / org name; may be ""
	PlanName       string   `json:"plan_name,omitempty"`
	BillingMode    string   `json:"billing_mode,omitempty"` // Billing* constants
	PlanMonthlyUSD *float64 `json:"plan_monthly_usd,omitempty"`
}

// Tokens is a token breakdown.
type Tokens struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_tokens"`
	CacheWrite int64 `json:"cache_write_tokens"`
	Reasoning  int64 `json:"reasoning_tokens"`
}

func (t *Tokens) Add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
	t.Reasoning += o.Reasoning
}

func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite + t.Reasoning }

// UsageEvent is one usage record (a single API call / message / turn, or an
// already-aggregated amount from a vendor API). The runtime buckets events into hours.
type UsageEvent struct {
	Provider   string
	AccountKey string
	Model      string
	Project    string // basename of repo/cwd only — never a full path
	Time       time.Time
	Source     string // Source* constants
	Tokens     Tokens
	Requests   int     // usually 1 per event
	CostUSD    float64 // API-equivalent for local logs (pricing.Cost), billed $ for SourceBillingAPI
	// DedupeKey, when non-empty, makes the runtime keep only one event per key across
	// all files/runs for this provider (e.g. Claude "messageId:requestId").
	DedupeKey string
}

// Limit is the current state of one quota window / balance.
type Limit struct {
	Provider    string     `json:"provider"`
	AccountKey  string     `json:"account_key"`
	Window      string     `json:"window"` // session|weekly|weekly_opus|monthly|daily|credits|...
	Label       string     `json:"label"`  // human text, e.g. "5-hour session"
	UsedPercent *float64   `json:"used_percent"`
	Used        *float64   `json:"used"`
	Limit       *float64   `json:"limit"`
	Unit        string     `json:"unit"` // percent|usd|requests|tokens|credits
	ResetsAt    *time.Time `json:"resets_at"`
}

// Result is what Collect returns.
type Result struct {
	Accounts []Account
	Events   []UsageEvent
	Limits   []Limit
	// Replace, when true for SourceBillingAPI/SourceProviderAPI data, means Events are
	// authoritative absolute totals for their hour buckets (not increments).
	Replace bool
}

// Env is handed to providers by the runtime.
type Env struct {
	Home        string       // user home dir
	OS          string       // runtime.GOOS
	Interactive bool         // true for `tally sync` in a TTY; false in daemon
	HTTP        *http.Client // 10s timeout, User-Agent set
	Cache       FileCache    // per-file parse cache (see below)
	Since       time.Time    // earliest time worth reporting (first run: 90 days back)
	Now         time.Time
	Options     map[string]string // per-provider options from config
	Logf        func(format string, args ...any)
	// StateDir is the agent's state dir, for the little a provider must remember between
	// runs (name files "<provider id>-…"). Empty when nothing should be persisted (tests).
	StateDir string
	apiKey   string
}

// APIKey returns the configured key for this provider (config first, then Info.EnvKeys).
func (e *Env) APIKey() string { return e.apiKey }

// WithAPIKey is used by the runtime only.
func (e *Env) WithAPIKey(k string) *Env { c := *e; c.apiKey = k; return &c }

// FileCache lets local-log providers skip unchanged files. The runtime persists it.
// Typical use:
//
//	for _, path := range files {
//	    events, err := env.Cache.Events(path, func() ([]core.UsageEvent, error) { return parse(path) })
//	    ...
//	}
//
// Events returns cached events when (size, mtime) are unchanged, else calls parse and stores.
// For append-only logs this is fine: the whole file is re-parsed when it grows.
type FileCache interface {
	Events(path string, parse func() ([]UsageEvent, error)) ([]UsageEvent, error)
}

/* ───────── registry ───────── */

var (
	regMu    sync.Mutex
	registry = map[string]Provider{}
)

// Register adds a provider; call from init(). Panics on duplicate IDs.
func Register(p Provider) {
	regMu.Lock()
	defer regMu.Unlock()
	id := p.Info().ID
	if _, dup := registry[id]; dup {
		panic("duplicate provider id: " + id)
	}
	registry[id] = p
}

// All returns providers sorted by ID.
func All() []Provider {
	regMu.Lock()
	defer regMu.Unlock()
	out := make([]Provider, 0, len(registry))
	for _, p := range registry {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Info().ID < out[j].Info().ID })
	return out
}

// Get returns a provider by ID.
func Get(id string) (Provider, bool) {
	regMu.Lock()
	defer regMu.Unlock()
	p, ok := registry[id]
	return p, ok
}
