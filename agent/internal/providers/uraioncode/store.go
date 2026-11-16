package uraioncode

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
	_ "modernc.org/sqlite"
)

const coworkProject = "cowork"

// row is one finished model step.
type row struct {
	partID, provider, model, kind  string
	projectID, worktree, directory string
	at                             time.Time
	input, output, reasoning       int64
	cacheRead, cacheWrite          int64
	cost                           float64
}

// dataDirs returns UraionCode data directories holding a database, in UraionCode's own
// order of precedence (option db_path, URAIONCODE_DATA_DIR, XDG_DATA_HOME, ~/.local/share).
// All of them are read: the daemon's environment can differ from the shell's, and the
// ledger's part ids make any overlap dedupe.
func dataDirs(env *core.Env) []string {
	var c []string
	if p := strings.TrimSpace(env.Options["db_path"]); p != "" {
		c = append(c, filepath.Dir(kit.ExpandHome(env.Home, p)))
	}
	if v := strings.TrimSpace(os.Getenv("URAIONCODE_DATA_DIR")); v != "" {
		c = append(c, kit.ExpandHome(env.Home, v))
	}
	c = append(c,
		filepath.Join(kit.DataHome(env.Home), "uraioncode"),
		filepath.Join(env.Home, ".local", "share", "uraioncode"),
	)
	seen := map[string]bool{}
	var out []string
	for _, d := range c {
		d = filepath.Clean(d)
		if seen[d] {
			continue
		}
		seen[d] = true
		if st, err := os.Stat(dbFile(d)); err == nil && st.Mode().IsRegular() {
			out = append(out, d)
		}
	}
	return out
}

func dbFile(dir string) string { return filepath.Join(dir, "uraioncode.db") }

// readStore reads every step at or after cutoff, strictly read-only. A database another
// process holds is read in place; if that fails it is read from a private copy.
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
	cdb, cleanup, cerr := idekit.OpenSQLiteRO(path)
	if cerr != nil {
		return nil, err
	}
	defer cleanup()
	return queryStore(ctx, cdb, cutoff)
}

// ledgerQuery reads the usage ledger (UraionCode 2026-11-15 and later).
const ledgerQuery = `SELECT u.part_id, u.provider_id, u.model_id, u.kind, u.project_id, u.time,
	u.input, u.output, u.reasoning, u.cache_read, u.cache_write, u.cost,
	COALESCE(p.worktree,''), COALESCE(s.directory,'')
	FROM usage u LEFT JOIN project p ON p.id = u.project_id LEFT JOIN session s ON s.id = u.root_id
	WHERE u.time >= ?`

// partsQuery reads step-finish parts the way the ledger migration backfills them, for
// databases written before the ledger existed.
const partsQuery = `SELECT p.id, COALESCE(json_extract(m.data,'$.providerID'),''), COALESCE(json_extract(m.data,'$.modelID'),''), '',
	COALESCE(s4.project_id, s3.project_id, s2.project_id, s.project_id, ''), p.time_created,
	COALESCE(json_extract(p.data,'$.tokens.input'),0), COALESCE(json_extract(p.data,'$.tokens.output'),0),
	COALESCE(json_extract(p.data,'$.tokens.reasoning'),0),
	COALESCE(json_extract(p.data,'$.tokens.cache.read'),0), COALESCE(json_extract(p.data,'$.tokens.cache.write'),0),
	COALESCE(json_extract(p.data,'$.cost'),0),
	COALESCE(pr.worktree,''), COALESCE(s.directory,'')
	FROM part p JOIN message m ON m.id = p.message_id JOIN session s ON s.id = p.session_id
	LEFT JOIN session s2 ON s2.id = s.parent_id
	LEFT JOIN session s3 ON s3.id = s2.parent_id
	LEFT JOIN session s4 ON s4.id = s3.parent_id
	LEFT JOIN project pr ON pr.id = COALESCE(s4.project_id, s3.project_id, s2.project_id, s.project_id)
	WHERE p.time_created >= ? AND json_extract(p.data,'$.type') = 'step-finish'`

func queryStore(ctx context.Context, db *sql.DB, cutoff time.Time) ([]row, error) {
	q := ledgerQuery
	if !kit.HasTable(ctx, db, "usage") {
		if !kit.HasTable(ctx, db, "part") || !kit.HasTable(ctx, db, "message") || !kit.HasTable(ctx, db, "session") {
			return nil, fmt.Errorf("uraioncode: database has no usage ledger or session tables")
		}
		q = partsQuery
	}
	since := int64(0)
	if !cutoff.IsZero() {
		since = cutoff.UnixMilli()
	}
	rs, err := db.QueryContext(ctx, q, since)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		var ms int64
		if err := rs.Scan(&r.partID, &r.provider, &r.model, &r.kind, &r.projectID, &ms,
			&r.input, &r.output, &r.reasoning, &r.cacheRead, &r.cacheWrite, &r.cost,
			&r.worktree, &r.directory); err != nil {
			return nil, err
		}
		if ms > 0 {
			r.at = time.UnixMilli(ms).UTC()
		}
		if r.kind == "" {
			r.kind = kindOf(r.provider, r.cost)
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// kindOf mirrors uraion_core::usage::kind for rows that predate the ledger.
func kindOf(provider string, cost float64) string {
	switch provider {
	case passthroughProvider:
		return "reported"
	case chatgptProvider:
		return "plan"
	case claudeProvider:
		return "estimate"
	case localProvider:
		return "local"
	}
	if cost > 0 {
		return "metered"
	}
	return "unpriced"
}

// projectOf names the step's project by folder name only: the project's worktree, else the
// session's directory. Cowork tasks are one project; the home directory is no project.
func projectOf(r row, home string) string {
	if r.projectID == coworkProject {
		return "cowork"
	}
	if name := core.ProjectName(r.worktree); name != "" {
		return name
	}
	dir := strings.TrimRight(strings.TrimSpace(r.directory), `/\`)
	if dir == "" || (home != "" && filepath.Clean(dir) == filepath.Clean(home)) {
		return ""
	}
	return core.ProjectName(dir)
}
