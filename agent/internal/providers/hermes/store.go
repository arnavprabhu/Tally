package hermes

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"time"

	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
	_ "modernc.org/sqlite" // pure-Go SQLite driver ("sqlite")
)

// row is one cumulative usage counter from state.db (a session_model_usage row, or a
// session's residual not covered by its per-route rows).
type row struct {
	session, model, provider, baseURL, mode, task string
	residual                                      bool
	calls                                         int64
	input, output, cacheRead, cacheWrite          int64
	reasoning                                     int64
	estCost, actualCost                           float64
	at                                            time.Time
	cwd, repoRoot                                 string
	// routeProvider/routeBaseURL override the recorded route for classification when Hermes
	// recorded none (aux calls whose route the aux client did not name; see inferAuxRoutes).
	routeProvider, routeBaseURL string
	// codexThread: the session ran turns on the codex app-server runtime
	// (sessions.model_config.codex_thread_id), whose turns the codex CLI also logs.
	codexThread bool
}

// route is the (provider, base URL) used to pick the billing route, pricing and auth.
// The DedupeKey keeps the recorded values so inference never changes event identity.
func (r row) route() (string, string) {
	if r.routeProvider != "" || r.routeBaseURL != "" {
		return r.routeProvider, r.routeBaseURL
	}
	return r.provider, r.baseURL
}

// dedupeKey identifies the counter across runs and Hermes homes (Hermes' profile repair can
// move a session between homes; the copy with the most tokens wins).
func (r row) dedupeKey() string {
	if r.residual {
		return "hermes:" + r.session + ":residual"
	}
	return "hermes:" + r.session + "\x1f" + r.model + "\x1f" + r.provider + "\x1f" + r.baseURL + "\x1f" + r.mode + "\x1f" + r.task
}

// readStore reads usage rows whose slot time is >= cutoff from a Hermes state.db, strictly
// read-only. A live WAL is read in place (mode=ro); if that fails the db and its sidecars
// are copied to a private temp dir and read there.
func readStore(ctx context.Context, path string, cutoff time.Time) ([]row, error) {
	db, err := kit.OpenReadOnly(path)
	if err == nil {
		var rows []row
		rows, err = queryStore(ctx, db, cutoff)
		db.Close()
		if err == nil {
			return rows, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	cdb, cleanup, cerr := openCopy(path)
	if cerr != nil {
		return nil, err
	}
	defer cleanup()
	return queryStore(ctx, cdb, cutoff)
}

func hasColumn(ctx context.Context, db *sql.DB, table, col string) bool {
	rs, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return false
	}
	defer rs.Close()
	for rs.Next() {
		var n string
		if rs.Scan(&n) == nil && n == col {
			return true
		}
	}
	return false
}

func queryStore(ctx context.Context, db *sql.DB, cutoff time.Time) ([]row, error) {
	if !kit.HasTable(ctx, db, "sessions") {
		return nil, fmt.Errorf("hermes: state.db has no sessions table")
	}
	since := float64(0)
	if !cutoff.IsZero() {
		since = float64(cutoff.Unix())
	}
	repoExpr := "''"
	if hasColumn(ctx, db, "sessions", "git_repo_root") {
		repoExpr = "COALESCE(s.git_repo_root,'')"
	}
	cwdExpr := "''"
	if hasColumn(ctx, db, "sessions", "cwd") {
		cwdExpr = "COALESCE(s.cwd,'')"
	}
	// Sessions that ran on the codex app-server runtime keep their codex thread id in
	// model_config (JSON). Only the key's presence is tested, in SQL, so the JSON is never
	// parsed or returned. instr (not json_type) because a malformed blob must not fail the scan.
	codexExpr := "0"
	if hasColumn(ctx, db, "sessions", "model_config") {
		codexExpr = `instr(COALESCE(s.model_config,''),'"codex_thread_id"') > 0`
	}
	hasUsage := kit.HasTable(ctx, db, "session_model_usage")

	var out []row
	covered := map[string]*row{} // session → summed per-route counters (for residuals)
	mainRoutes := map[[2]string]row{}
	sessRoutes := map[string]sessRoute{}
	if hasUsage {
		q := `SELECT u.session_id, COALESCE(u.model,''), COALESCE(u.billing_provider,''), COALESCE(u.billing_base_url,''),
			COALESCE(u.billing_mode,''), COALESCE(u.task,''), COALESCE(u.api_call_count,0),
			COALESCE(u.input_tokens,0), COALESCE(u.output_tokens,0), COALESCE(u.cache_read_tokens,0),
			COALESCE(u.cache_write_tokens,0), COALESCE(u.reasoning_tokens,0),
			COALESCE(u.estimated_cost_usd,0), COALESCE(u.actual_cost_usd,0),
			COALESCE(u.first_seen, s.started_at, 0), ` + cwdExpr + `, ` + repoExpr + `,
			COALESCE(s.model,''), COALESCE(s.billing_provider,''), COALESCE(s.billing_base_url,''), ` + codexExpr + `
			FROM session_model_usage u LEFT JOIN sessions s ON s.id = u.session_id
			WHERE COALESCE(u.first_seen, s.started_at, 0) >= ? OR COALESCE(s.started_at, 0) >= ?`
		rs, err := db.QueryContext(ctx, q, since, since)
		if err != nil {
			return nil, err
		}
		for rs.Next() {
			var r row
			var at float64
			var sr sessRoute
			if err := rs.Scan(&r.session, &r.model, &r.provider, &r.baseURL, &r.mode, &r.task, &r.calls,
				&r.input, &r.output, &r.cacheRead, &r.cacheWrite, &r.reasoning, &r.estCost, &r.actualCost,
				&at, &r.cwd, &r.repoRoot, &sr.model, &sr.provider, &sr.baseURL, &r.codexThread); err != nil {
				rs.Close()
				return nil, err
			}
			r.at = unixTime(at)
			sessRoutes[r.session] = sr
			if r.task == "" && (r.provider != "" || r.baseURL != "") {
				// Earliest main-loop route per (session, model): stable, because rows only grow
				// and a later-created row always has a later first_seen.
				k := [2]string{r.session, r.model}
				if m, ok := mainRoutes[k]; !ok || r.at.Before(m.at) {
					mainRoutes[k] = r
				}
			}
			c := covered[r.session]
			if c == nil {
				c = &row{}
				covered[r.session] = c
			}
			c.calls += r.calls
			c.input += r.input
			c.output += r.output
			c.cacheRead += r.cacheRead
			c.cacheWrite += r.cacheWrite
			c.estCost += r.estCost
			c.actualCost += r.actualCost
			if r.at.Before(cutoff) {
				continue // only fetched to complete the session's residual sum
			}
			out = append(out, r)
		}
		if err := rs.Close(); err != nil {
			return nil, err
		}
		if err := rs.Err(); err != nil {
			return nil, err
		}
		inferAuxRoutes(out, mainRoutes, sessRoutes)
	}

	// Residual per session (sessions counters minus per-route rows), like Hermes /insights.
	q := `SELECT s.id, COALESCE(s.model,''), COALESCE(s.billing_provider,''), COALESCE(s.billing_base_url,''),
		COALESCE(s.billing_mode,''), COALESCE(s.api_call_count,0),
		COALESCE(s.input_tokens,0), COALESCE(s.output_tokens,0), COALESCE(s.cache_read_tokens,0),
		COALESCE(s.cache_write_tokens,0), COALESCE(s.estimated_cost_usd,0), COALESCE(s.actual_cost_usd,0),
		COALESCE(s.started_at,0), ` + cwdExpr + `, ` + repoExpr + `, ` + codexExpr + `
		FROM sessions s WHERE COALESCE(s.started_at,0) >= ?
		AND (COALESCE(s.input_tokens,0)+COALESCE(s.output_tokens,0)+COALESCE(s.cache_read_tokens,0)+COALESCE(s.cache_write_tokens,0)) > 0`
	rs, err := db.QueryContext(ctx, q, since)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var s row
		var at float64
		if err := rs.Scan(&s.session, &s.model, &s.provider, &s.baseURL, &s.mode, &s.calls,
			&s.input, &s.output, &s.cacheRead, &s.cacheWrite, &s.estCost, &s.actualCost,
			&at, &s.cwd, &s.repoRoot, &s.codexThread); err != nil {
			return nil, err
		}
		s.at = unixTime(at)
		c := covered[s.session]
		if c == nil {
			c = &row{}
		}
		r := s
		r.residual = true
		r.calls = max(0, s.calls-c.calls)
		r.input = max(0, s.input-c.input)
		r.output = max(0, s.output-c.output)
		r.cacheRead = max(0, s.cacheRead-c.cacheRead)
		r.cacheWrite = max(0, s.cacheWrite-c.cacheWrite)
		r.reasoning = 0
		r.estCost = math.Max(0, s.estCost-c.estCost)
		r.actualCost = math.Max(0, s.actualCost-c.actualCost)
		if r.input+r.output+r.cacheRead+r.cacheWrite == 0 {
			continue
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

type sessRoute struct{ model, provider, baseURL string }

// inferAuxRoutes gives auxiliary rows (title generation, compression, ...) that Hermes stored
// without any route the route their model was served on. Hermes deliberately does not let aux
// rows inherit the main-loop route (vision may run elsewhere), but with route auto-detection
// the aux client reuses the main provider and sometimes records it as empty. Left alone such
// rows land in an "Unknown route" API account, so subscription usage (e.g. ChatGPT titles on
// gpt-6-luna) would be priced as pay-per-token. Only an exact model match is trusted: the
// session's earliest main-loop row for that model, else the session's route if it names the
// same model.
func inferAuxRoutes(rows []row, main map[[2]string]row, sess map[string]sessRoute) {
	for i := range rows {
		r := &rows[i]
		if r.task == "" || r.provider != "" || r.baseURL != "" {
			continue
		}
		if m, ok := main[[2]string{r.session, r.model}]; ok {
			r.routeProvider, r.routeBaseURL = m.provider, m.baseURL
		} else if s := sess[r.session]; s.model == r.model && (s.provider != "" || s.baseURL != "") {
			r.routeProvider, r.routeBaseURL = s.provider, s.baseURL
		}
	}
}

func unixTime(f float64) time.Time {
	if f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return time.Time{}
	}
	if f > 1e12 { // milliseconds
		f /= 1000
	}
	sec, frac := math.Modf(f)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

/* ───────── copy-to-temp fallback (from idekit.OpenSQLiteRO) ───────── */

func openCopy(path string) (*sql.DB, func(), error) {
	dir, err := os.MkdirTemp("", "tally-hermes-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	dst := filepath.Join(dir, "state.db")
	if err := copyFile(path, dst); err != nil {
		cleanup()
		return nil, func() {}, err
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suf); err == nil {
			_ = copyFile(path+suf, dst+suf)
		}
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: dst}).EscapedPath())
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		cleanup()
		return nil, func() {}, err
	}
	return db, func() { db.Close(); cleanup() }, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
