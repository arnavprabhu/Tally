// Package runtime runs providers, buckets their events into hourly rows, tracks what
// the server already has, and uploads the changes (SPEC "Agent CLI").
package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	goruntime "runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/cache"
	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/state"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

// Tunables.
const (
	CollectBudget   = 60 * time.Second
	MaxParallel     = 8
	FirstLookback   = 90 * 24 * time.Hour
	RerunOverlap    = 48 * time.Hour
	LedgerRetention = 120 * 24 * time.Hour
	DetectTimeout   = 3 * time.Second
	// ExplicitOption is set in Env.Options when the user explicitly enabled the provider
	// (`tally providers enable <id>`). It is NOT Keychain consent: daemon Keychain reads
	// need a documented per-provider opt-in option (e.g. claude keychain=1; see SPEC.md).
	ExplicitOption = "tally.explicitly_enabled"
)

// Runtime holds everything a sync needs.
type Runtime struct {
	Cfg         *config.Config
	Store       *state.Store
	Cache       *cache.Cache
	Version     string
	Server      string // resolved server URL
	Interactive bool
	Logf        func(format string, args ...any)
	Now         func() time.Time
	Home        string
	Client      *upload.Client // nil → built from Server + Cfg.AuthToken()
	// Prices, when set, is asked to refresh the price table at the start of every sync
	// (the CLI sets a *pricing.Live). Nil prices with the table already active.
	Prices PriceRefresher
}

// PriceRefresher brings the active price table up to date; it reports whether any
// price changed. A failure must leave the active table as it was.
type PriceRefresher interface {
	Refresh(ctx context.Context, now time.Time) (changed bool, err error)
}

// UserAgent is the agent UA string.
func UserAgent(version string) string {
	return fmt.Sprintf("tally-agent/%s (%s/%s)", version, goruntime.GOOS, goruntime.GOARCH)
}

// DeviceInfo describes this machine.
func DeviceInfo() upload.Device {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	if h == "" {
		h = "unknown"
	}
	return upload.Device{Hostname: h, OS: goruntime.GOOS, Arch: goruntime.GOARCH}
}

type uaTransport struct {
	ua   string
	base http.RoundTripper
}

func (t uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("User-Agent") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("User-Agent", t.ua)
	}
	return t.base.RoundTrip(r)
}

// ProviderHTTPClient is the 10s-timeout client handed to providers.
func ProviderHTTPClient(version string) *http.Client {
	return &http.Client{Timeout: 10 * time.Second, Transport: uaTransport{ua: UserAgent(version), base: http.DefaultTransport}}
}

func (r *Runtime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// logf is the single sink for runtime and provider log lines (agent.log): user file
// paths are reduced to their basename here (SPEC privacy invariant), so providers that
// log a path or an *os.PathError can't leak directory names.
func (r *Runtime) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf("%s", core.RedactPaths(fmt.Sprintf(format, args...), r.home()))
	}
}

func (r *Runtime) home() string {
	if r.Home != "" {
		return r.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// Env builds the provider environment (API key and options applied).
func (r *Runtime) Env(p core.Provider, since time.Time, httpc *http.Client) *core.Env {
	info := p.Info()
	opts := map[string]string{}
	for k, v := range r.Cfg.Options(info.ID) {
		opts[k] = v
	}
	if r.Cfg.ExplicitlyEnabled(info.ID) {
		opts[ExplicitOption] = "true"
	}
	var fc core.FileCache
	if r.Cache != nil {
		fc = r.Cache.For(info.ID)
	} else {
		fc = passthrough{}
	}
	env := &core.Env{
		Home: r.home(), OS: goruntime.GOOS, Interactive: r.Interactive, HTTP: httpc,
		Cache: fc, Since: since, Now: r.now(), Options: opts,
		Logf: func(format string, args ...any) { r.logf("["+info.ID+"] "+format, args...) },
	}
	if r.Store != nil {
		env.StateDir = r.Store.Dir
	}
	key, _ := r.Cfg.APIKey(info.ID, info.EnvKeys)
	return env.WithAPIKey(key)
}

type passthrough struct{}

func (passthrough) Events(_ string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	return parse()
}

// ProviderStatus is one row of `tally providers`.
type ProviderStatus struct {
	Info     core.Info
	Detected bool
	Enabled  bool
	KeyFrom  string // "config", env var name, or ""
	Error    string // detect panic/timeout
}

// Detect runs p.Detect with panic recovery and a timeout.
func Detect(p core.Provider, env *core.Env) (ok bool, err error) {
	ch := make(chan struct{})
	go func() {
		defer close(ch)
		defer func() {
			if rec := recover(); rec != nil {
				ok, err = false, fmt.Errorf("detect panic: %v", rec)
			}
		}()
		ok = p.Detect(env)
	}()
	select {
	case <-ch:
		return ok, err
	case <-time.After(DetectTimeout):
		return false, errors.New("detect timed out")
	}
}

// Statuses detects all registered providers in parallel.
func (r *Runtime) Statuses() []ProviderStatus {
	all := core.All()
	out := make([]ProviderStatus, len(all))
	httpc := ProviderHTTPClient(r.Version)
	since := r.now().Add(-FirstLookback)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for i, p := range all {
		wg.Add(1)
		go func(i int, p core.Provider) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			info := safeInfo(p)
			st := ProviderStatus{Info: info}
			_, st.KeyFrom = r.Cfg.APIKey(info.ID, info.EnvKeys)
			det, err := Detect(p, r.Env(p, since, httpc))
			st.Detected = det
			if err != nil {
				st.Error = err.Error()
			}
			st.Enabled = r.Cfg.Enabled(info.ID, info.DefaultOn)
			out[i] = st
		}(i, p)
	}
	wg.Wait()
	return out
}

func safeInfo(p core.Provider) (info core.Info) {
	defer func() {
		if rec := recover(); rec != nil {
			info = core.Info{ID: fmt.Sprintf("%T", p), Name: "invalid provider"}
		}
	}()
	return p.Info()
}

// ProviderRun is one provider's collection outcome.
type ProviderRun struct {
	ID       string
	Result   *core.Result
	Err      error
	Duration time.Duration
	Since    time.Time
	Rescan   int // the provider's core.Info.Rescan
}

// SelectOptions controls which providers run.
type SelectOptions struct {
	Only []string // explicit ids: run these (if detected) even when disabled
}

// CollectAll runs enabled+detected providers (bounded parallelism, 60s budget each,
// panics recovered).
func (r *Runtime) CollectAll(ctx context.Context, sel SelectOptions, provStates map[string]*state.ProviderState) []ProviderRun {
	only := map[string]bool{}
	for _, id := range sel.Only {
		only[strings.ToLower(strings.TrimSpace(id))] = true
	}
	now := r.now()
	floor := now.Add(-FirstLookback)
	httpc := ProviderHTTPClient(r.Version)

	type job struct {
		p     core.Provider
		since time.Time
	}
	var jobs []job
	for _, p := range core.All() {
		info := safeInfo(p)
		if len(only) > 0 && !only[info.ID] {
			continue
		}
		if len(only) == 0 && !r.Cfg.Enabled(info.ID, info.DefaultOn) {
			continue
		}
		since := floor
		if ps := provStates[info.ID]; ps != nil && !ps.LastSuccess.IsZero() && ps.Rescan >= info.Rescan {
			if s := ps.LastSuccess.Add(-RerunOverlap); s.After(since) {
				since = s
			}
		}
		det, err := Detect(p, r.Env(p, since, httpc))
		if err != nil {
			r.logf("[%s] %v", info.ID, err)
		}
		if !det {
			if len(only) > 0 {
				r.logf("[%s] not detected on this machine", info.ID)
			}
			continue
		}
		jobs = append(jobs, job{p, since})
	}

	runs := make([]ProviderRun, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxParallel)
	for i, j := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			runs[i] = r.collectOne(ctx, j.p, r.Env(j.p, j.since, httpc), j.since)
		}(i, j)
	}
	wg.Wait()
	return runs
}

func (r *Runtime) collectOne(parent context.Context, p core.Provider, env *core.Env, since time.Time) ProviderRun {
	info := safeInfo(p)
	id := info.ID
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, CollectBudget)
	defer cancel()
	type res struct {
		r   *core.Result
		err error
	}
	ch := make(chan res, 1)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				r.logf("[%s] panic: %v\n%s", id, rec, debug.Stack())
				ch <- res{nil, fmt.Errorf("panic: %v", rec)}
			}
		}()
		out, err := p.Collect(ctx, env)
		ch <- res{out, err}
	}()
	var out res
	select {
	case out = <-ch:
	case <-ctx.Done():
		// Give a well-behaved provider a moment to return partial results.
		select {
		case out = <-ch:
		case <-time.After(3 * time.Second):
			out = res{nil, fmt.Errorf("timed out after %s", CollectBudget)}
		}
	}
	return ProviderRun{ID: id, Result: out.r, Err: out.err, Duration: time.Since(start), Since: since, Rescan: info.Rescan}
}

// SyncOptions controls one sync.
type SyncOptions struct {
	DryRun    bool
	Full      bool     // re-upload every bucket in the ledger
	Providers []string // --provider filter
}

// SyncResult is what a sync produced.
type SyncResult struct {
	Summary state.LastSync
	Payload *upload.Payload // full (unchunked) payload; set for dry runs
}

// Sync collects, merges into the ledger, and uploads changed buckets + limits + accounts.
func (r *Runtime) Sync(ctx context.Context, opt SyncOptions) (*SyncResult, error) {
	now := r.now()
	sum := state.LastSync{At: now.UTC(), DryRun: opt.DryRun}
	token := r.Cfg.AuthToken()
	if token == "" && !opt.DryRun {
		return nil, errors.New("not logged in — run `tally login` first")
	}

	provStates, err := r.Store.LoadProviders()
	if err != nil {
		r.logf("providers state: %v (resetting)", err)
	}
	owner := r.Server + "#" + r.Cfg.DeviceID
	ledger, err := r.Store.LoadBuckets(owner)
	if err != nil {
		r.logf("bucket ledger: %v (resetting)", err)
	}
	if opt.Full {
		for _, rec := range ledger.Items {
			rec.UploadedHash = ""
		}
	}

	// Prices first: everything collected below is priced with the refreshed table. A
	// change is dated now, so it only reaches usage from this sync on (pricing.Live).
	if r.Prices != nil {
		switch changed, err := r.Prices.Refresh(ctx, now); {
		case err != nil:
			r.logf("pricing: %v (keeping %s)", err, pricing.Version())
		case changed:
			r.logf("pricing: prices updated, now %s", pricing.Version())
		}
	}

	runs := r.CollectAll(ctx, SelectOptions{Only: opt.Providers}, provStates)

	minT, maxT := now.Add(-FirstLookback), now.Add(time.Hour)
	var accounts []core.Account
	var limits []core.Limit
	var incEvents, replEvents []core.UsageEvent
	for _, run := range runs {
		ps := provStates[run.ID]
		if ps == nil {
			ps = &state.ProviderState{}
			provStates[run.ID] = ps
		}
		ps.LastRun = now.UTC()
		psum := state.ProviderSummary{ID: run.ID, Millis: run.Duration.Milliseconds()}
		if run.Err != nil {
			psum.Error = core.RedactPaths(run.Err.Error(), r.home()) // persisted + shown by `tally status`
			ps.LastError = psum.Error
			r.logf("[%s] error: %s", run.ID, psum.Error)
		} else {
			ps.LastError = ""
		}
		if res := run.Result; res != nil {
			evs := make([]core.UsageEvent, 0, len(res.Events))
			for _, e := range res.Events {
				if NormalizeEvent(&e, run.ID, minT, maxT, res.Replace) {
					evs = append(evs, e)
				}
			}
			evs = Dedupe(evs)
			psum.Events = len(evs)
			psum.Buckets = len(Bucketize(evs))
			if res.Replace {
				replEvents = append(replEvents, evs...)
			} else {
				incEvents = append(incEvents, evs...)
			}
			for _, a := range res.Accounts {
				if a.Provider == "" {
					a.Provider = run.ID
				}
				accounts = append(accounts, a)
			}
			for _, l := range res.Limits {
				if l.Provider == "" {
					l.Provider = run.ID
				}
				if l.Window == "" {
					continue
				}
				limits = append(limits, l)
			}
			psum.Accounts, psum.Limits = len(res.Accounts), len(res.Limits)
		}
		if run.Err == nil && !opt.DryRun {
			ps.LastSuccess = now.UTC()
			ps.Rescan = run.Rescan
		}
		sum.Providers = append(sum.Providers, psum)
	}
	sort.Slice(sum.Providers, func(i, j int) bool { return sum.Providers[i].ID < sum.Providers[j].ID })

	sum.ChangedBuckets = Merge(ledger, Bucketize(incEvents), false) + Merge(ledger, Bucketize(replEvents), true)
	ledger.Prune(now.Add(-LedgerRetention))
	sum.TotalBuckets = len(ledger.Items)

	var filter func(BucketKey) bool
	if len(opt.Providers) > 0 {
		ran := map[string]bool{}
		for _, run := range runs {
			ran[run.ID] = true
		}
		filter = func(k BucketKey) bool { return ran[k.Provider] }
	}
	rows, keys := Pending(ledger, filter)
	accounts = MergeAccounts(accounts)
	limits = MergeLimits(limits)
	payload := upload.Payload{AgentVersion: r.Version, Device: DeviceInfo(), Accounts: accounts, Usage: rows}
	for _, l := range limits {
		payload.Limits = append(payload.Limits, upload.LimitFromCore(l))
	}
	payload.Normalize()
	sum.Accounts = len(accounts)

	if opt.DryRun {
		if r.Cache != nil {
			_ = r.Cache.Save()
		}
		sum.UploadedUsage, sum.UploadedLimits = len(rows), len(payload.Limits)
		sum.OK = true
		return &SyncResult{Summary: sum, Payload: &payload}, nil
	}

	// Persist collection results before uploading so a failed upload is retried later.
	if r.Cache != nil {
		if err := r.Cache.Save(); err != nil {
			r.logf("cache save: %v", err)
		}
	}
	if err := r.Store.SaveBuckets(ledger); err != nil {
		return nil, fmt.Errorf("save ledger: %w", err)
	}
	if err := r.Store.SaveProviders(provStates); err != nil {
		r.logf("save provider state: %v", err)
	}

	client := r.Client
	if client == nil {
		client = upload.New(r.Server, token, UserAgent(r.Version))
	}
	prev, _ := r.Store.LoadLastSync()
	if prev != nil {
		sum.LastSuccessAt = prev.LastSuccessAt
	}
	var upErr error
	offset := 0
	for _, chunk := range upload.Chunk(payload, upload.MaxUsagePerRequest, upload.MaxLimitsPerRequest) {
		if _, err := client.Ingest(ctx, chunk); err != nil {
			upErr = err
			break
		}
		for i := range chunk.Usage {
			rec := ledger.Items[keys[offset+i]]
			rec.UploadedHash = rec.Hash
		}
		offset += len(chunk.Usage)
		sum.UploadedUsage += len(chunk.Usage)
		sum.UploadedLimits += len(chunk.Limits)
		if err := r.Store.SaveBuckets(ledger); err != nil {
			upErr = fmt.Errorf("save ledger: %w", err)
			break
		}
	}
	if upErr != nil {
		sum.Error = upErr.Error()
	} else {
		sum.OK = true
		sum.LastSuccessAt = now.UTC()
	}
	if err := r.Store.SaveLastSync(&sum); err != nil {
		r.logf("save last sync: %v", err)
	}
	return &SyncResult{Summary: sum}, upErr
}
