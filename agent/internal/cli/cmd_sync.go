package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/cache"
	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
	"github.com/arnavprabhu/tally/agent/internal/state"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

/* ───────── sync ───────── */

func cmdSync(b Build, args []string) error {
	fs := newFlags("sync")
	dry := fs.Bool("dry-run", false, "collect and print the JSON payload; upload nothing")
	asJSON := fs.Bool("json", false, "print the sync summary as JSON")
	full := fs.Bool("full", false, "re-upload every bucket from the last 120 days")
	verbose := fs.Bool("verbose", false, "log provider details to stderr")
	var only listFlag
	fs.Var(&only, "provider", "only this provider (repeatable or comma-separated)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageErr("unexpected argument %q", fs.Arg(0))
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	if cfg.AuthToken() == "" && !*dry {
		return errors.New("not logged in — run `tally login` (or `tally sync --dry-run` to preview)")
	}
	lock, err := st.AcquireLock(30 * time.Second)
	if err != nil {
		return err
	}
	defer lock.Release()

	var logf func(string, ...any)
	if *verbose {
		logf = func(f string, a ...any) { fmt.Fprintf(stderr, f+"\n", a...) }
	}
	rt := newRuntime(b, cfg, st, isTTY(os.Stdin), logf)
	ctx, cancel := signalContext()
	defer cancel()
	res, err := rt.Sync(ctx, runtime.SyncOptions{DryRun: *dry, Full: *full, Providers: only})
	if res == nil {
		return err
	}
	if *dry {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if *asJSON {
			return enc.Encode(map[string]any{"summary": res.Summary, "payload": res.Payload})
		}
		if err := enc.Encode(res.Payload); err != nil {
			return err
		}
		printSummary(res.Summary, stderr)
		return nil
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res.Summary)
	} else {
		printSummary(res.Summary, stdout)
	}
	return err
}

func printSummary(s state.LastSync, w interface{ Write([]byte) (int, error) }) {
	if len(s.Providers) == 0 {
		fmt.Fprintln(w, "no enabled providers detected — see `tally providers`")
	}
	for _, p := range s.Providers {
		line := fmt.Sprintf("%-16s %7d events %6d buckets %3d limits %6.1fs", p.ID, p.Events, p.Buckets, p.Limits, float64(p.Millis)/1000)
		if p.Error != "" {
			line += "  error: " + p.Error
		}
		fmt.Fprintln(w, line)
	}
	verb := "uploaded"
	if s.DryRun {
		verb = "would upload"
	}
	fmt.Fprintf(w, "%s %d usage rows, %d limits, %d accounts (%d buckets changed, %d tracked)\n",
		verb, s.UploadedUsage, s.UploadedLimits, s.Accounts, s.ChangedBuckets, s.TotalBuckets)
	if s.Error != "" {
		fmt.Fprintln(w, "upload failed: "+s.Error)
	}
}

/* ───────── daemon ───────── */

const maxLogBytes = 5 << 20

func cmdDaemon(b Build, args []string) error {
	fs := newFlags("daemon")
	verbose := fs.Bool("verbose", false, "log provider details")
	once := fs.Bool("once", false, "run a single iteration and exit (testing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)
	ctx, cancel := signalContext()
	defer cancel()

	// One daemon per state dir: a second copy (service + a manual `tally daemon`, or a
	// cron fallback racing the service) waits instead of exiting, so a service manager
	// doesn't restart-loop it.
	dl, err := acquireDaemonLock(ctx, st, logger, *once)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	defer dl.release()
	logger.Printf("tally daemon %s starting (state %s, pid %d)", b.Version, st.Dir, os.Getpid())

	fc := cache.Open(cachePath(st), b.Version) // shared across iterations
	failures := 0
	serverInterval := 0
	var configFetchedAt time.Time
	loggedOutNoted := false
	for {
		rotateLog(st.Path("agent.log"))
		stamp := configStamp() // taken before reading, so edits made mid-sync still wake us
		cfg, err := loadConfig()
		wait := time.Duration(config.DefaultSyncInterval) * time.Second
		if !*once && maybeAutoUpdate(ctx, b, cfg, st, logger) {
			dl.release()
			restartSelf(logger) // only returns if exec failed; the service manager restarts us
			return nil
		}
		if err != nil {
			logger.Printf("config: %v", err)
		} else if cfg.AuthToken() == "" {
			if !loggedOutNoted {
				logger.Printf("not logged in — waiting for `tally login` (picked up automatically)")
				loggedOutNoted = true
			}
			failures = 0
		} else {
			loggedOutNoted = false
			if time.Since(configFetchedAt) >= agentConfigEvery {
				configFetchedAt = time.Now()
				if ac := fetchAgentConfig(ctx, b, cfg); ac != nil {
					serverInterval = ac.SyncIntervalSeconds
					if ac.MinAgentVersion != "" && versionLess(b.Version, ac.MinAgentVersion) {
						logger.Printf("this agent (%s) is older than the server minimum %s — run `tally update`", b.Version, ac.MinAgentVersion)
					}
				}
			}
			wait = interval(cfg, serverInterval)
			err := syncOnce(ctx, b, cfg, st, fc, logger, *verbose)
			switch {
			case err == nil:
				failures = 0
				wait = untilNextSlot(time.Now(), wait)
			case errors.Is(err, context.Canceled):
				logger.Printf("stopping")
				return nil
			case errors.Is(err, upload.ErrUnauthorized):
				logger.Printf("sync failed: %v", err)
				failures++
				wait = time.Hour
			default:
				logger.Printf("sync failed: %v", err)
				failures++
				wait = jitter(backoff(failures, wait))
			}
		}
		if *once {
			return nil
		}
		// Sleep, but wake as soon as the config changes (login, logout, re-link after a
		// rejected token, settings) so a fresh login syncs within seconds.
		if woke := sleepUntilConfigChange(ctx, stamp, wait); woke {
			logger.Printf("config changed — syncing now")
			failures = 0
		}
		if ctx.Err() != nil {
			logger.Printf("stopping")
			return nil
		}
	}
}

const configPollEvery = 3 * time.Second

func configStamp() string {
	fi, err := os.Stat(config.Path())
	if err != nil {
		return "missing"
	}
	return fmt.Sprintf("%d/%d", fi.ModTime().UnixNano(), fi.Size())
}

// sleepUntilConfigChange waits d, returning true early (immediately, if it already
// happened) when the config file differs from the given stamp.
func sleepUntilConfigChange(ctx context.Context, start string, d time.Duration) bool {
	if configStamp() != start {
		return true
	}
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	tick := time.NewTicker(configPollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-tick.C:
			if configStamp() != start {
				return true
			}
		}
	}
}

func syncOnce(ctx context.Context, b Build, cfg *config.Config, st *state.Store, fc *cache.Cache, logger *log.Logger, verbose bool) error {
	lock, err := st.AcquireLock(5 * time.Minute)
	if err != nil {
		return err
	}
	defer lock.Release()
	logf := func(f string, a ...any) {
		if verbose {
			logger.Printf(f, a...)
		}
	}
	rt := newRuntimeWith(b, cfg, st, fc, false, logf)
	start := time.Now()
	res, err := rt.Sync(ctx, runtime.SyncOptions{})
	if res != nil {
		s := res.Summary
		nerr := 0
		for _, p := range s.Providers {
			if p.Error != "" {
				nerr++
				logger.Printf("[%s] %s", p.ID, p.Error)
			}
		}
		if err == nil {
			logger.Printf("sync ok in %.1fs: %d providers (%d errors), %d usage rows, %d limits, %d accounts",
				time.Since(start).Seconds(), len(s.Providers), nerr, s.UploadedUsage, s.UploadedLimits, s.Accounts)
		}
	}
	return err
}

func fetchAgentConfig(ctx context.Context, b Build, cfg *config.Config) *upload.AgentConfig {
	c := upload.New(cfg.ServerURL(b.DefaultServer), cfg.AuthToken(), runtime.UserAgent(b.Version))
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ac, err := c.FetchAgentConfig(cctx)
	if err != nil {
		return nil
	}
	return ac
}

func interval(cfg *config.Config, server int) time.Duration {
	s := cfg.SyncIntervalSeconds
	if s <= 0 {
		s = server
	}
	if s <= 0 {
		s = config.DefaultSyncInterval
	}
	if s < 60 {
		s = 60
	}
	return time.Duration(s) * time.Second
}

// backoff: 1m, 2m, 4m, … capped at 30m (never longer than needed to beat the interval cap).
func backoff(failures int, base time.Duration) time.Duration {
	d := time.Minute << min(failures-1, 5)
	if d > 30*time.Minute {
		d = 30 * time.Minute
	}
	if d < base && failures > 3 {
		d = base
	}
	return d
}

// agentConfigEvery is how often the daemon re-reads /api/agent/config (sync interval,
// minimum version). It rides along with a sync, so it never wakes the database on its own.
const agentConfigEvery = time.Hour

// untilNextSlot returns how long to wait for the next sync slot. Slots sit on fixed
// wall-clock boundaries (multiples of interval in UTC, plus a small offset),
// so every machine syncs within the same minute and the server's database wakes once per
// interval for the whole fleet instead of once per machine. The offset lets the hour that
// just ended close first; the spread keeps machines from hitting the server in lockstep.
func untilNextSlot(now time.Time, interval time.Duration) time.Duration {
	offset := min(2*time.Minute, interval/4)
	spread := min(time.Minute, interval/10)
	next := now.Truncate(interval).Add(offset)
	for next.Sub(now) < 30*time.Second {
		next = next.Add(interval)
	}
	if spread > 0 {
		next = next.Add(time.Duration(rand.Int64N(int64(spread))))
	}
	return next.Sub(now)
}

func jitter(d time.Duration) time.Duration {
	j := int64(d) / 10
	if j <= 0 {
		return d
	}
	return d - time.Duration(j) + time.Duration(rand.Int64N(2*j))
}

func rotateLog(path string) {
	st, err := os.Stat(path)
	if err != nil {
		return
	}
	if st.Size() > maxLogBytes {
		_ = os.Truncate(path, 0)
	}
	// Keep agent.log private even if the service manager (or an older install) made it 0644.
	if st.Mode().Perm() != 0o600 {
		_ = os.Chmod(path, 0o600)
	}
}

// versionLess compares dotted numeric versions ("0.1.10" < "0.2"); "dev" is never older.
func versionLess(a, b string) bool {
	if a == "dev" || a == "" {
		return false
	}
	pa, pb := splitVer(a), splitVer(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func splitVer(v string) []int {
	var out []int
	n, has := 0, false
	for _, c := range v + "." {
		switch {
		case c >= '0' && c <= '9':
			n, has = n*10+int(c-'0'), true
		case c == '.':
			if has {
				out = append(out, n)
			}
			n, has = 0, false
		default:
			if has {
				out = append(out, n)
			}
			return out
		}
	}
	return out
}
