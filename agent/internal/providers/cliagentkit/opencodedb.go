package cliagentkit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

// OpenCodeRow is one assistant usage record from an OpenCode-family SQLite database
// (OpenCode and its fork Kilo CLI share the schema).
type OpenCodeRow struct {
	ID         string // message id (dedupe across legacy/v2 tables)
	PartID     string // step-finish part id, "" for message-level rows
	ProviderID string // backend id recorded by OpenCode (e.g. "anthropic", "opencode-go")
	Model      string
	Time       time.Time
	Cost       float64 // recorded cost (0 when absent)
	Tokens     core.Tokens
	Dir        string // session cwd (full path; callers must reduce with core.ProjectName)
}

// OpenCodeDBPath resolves an OpenCode-family database: $<envVar> (filename or absolute path)
// inside <dataHome>/<app>/, default <app>.db.
func OpenCodeDBPath(home, app, envVar string) string {
	dir := filepath.Join(DataHome(home), app)
	name := app + ".db"
	if envVar != "" {
		if v := strings.TrimSpace(os.Getenv(envVar)); v != "" {
			if v == ":memory:" {
				return ""
			}
			if filepath.IsAbs(v) {
				return v
			}
			name = v
		}
	}
	return filepath.Join(dir, name)
}

// OpenCodeDBPaths resolves every OpenCode database to scan: an explicit $<envVar>
// (filename or absolute path) wins; otherwise <dataHome>/opencode/opencode.db plus the
// private data home of each T3 Code OpenCode instance (when t3 is true). See
// T3OpenCodeDataHomes.
func OpenCodeDBPaths(home, envVar string, t3 bool) []string {
	if envVar != "" {
		if v := strings.TrimSpace(os.Getenv(envVar)); v != "" {
			if v == ":memory:" {
				return nil
			}
			if filepath.IsAbs(v) {
				return []string{v}
			}
			return []string{filepath.Join(DataHome(home), "opencode", v)}
		}
	}
	paths := []string{filepath.Join(DataHome(home), "opencode", "opencode.db")}
	if t3 {
		for _, dir := range T3OpenCodeDataHomes(home) {
			paths = append(paths, filepath.Join(dir, "opencode", "opencode.db"))
		}
	}
	seen := map[string]bool{}
	out := paths[:0]
	for _, p := range paths {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

type ocTokens struct {
	Total     *int64 `json:"total"`
	Input     int64  `json:"input"`
	Output    int64  `json:"output"`
	Reasoning int64  `json:"reasoning"`
	Cache     struct {
		Read  int64 `json:"read"`
		Write int64 `json:"write"`
	} `json:"cache"`
}

func parseOCTokens(s sql.NullString) (core.Tokens, bool) {
	if !s.Valid || s.String == "" {
		return core.Tokens{}, false
	}
	var t ocTokens
	if json.Unmarshal([]byte(s.String), &t) != nil {
		return core.Tokens{}, false
	}
	if t.Input < 0 || t.Output < 0 || t.Reasoning < 0 || t.Cache.Read < 0 || t.Cache.Write < 0 {
		return core.Tokens{}, false
	}
	// OpenCode separates input from cache counts and output from reasoning.
	return core.Tokens{Input: t.Input, Output: t.Output, Reasoning: t.Reasoning, CacheRead: t.Cache.Read, CacheWrite: t.Cache.Write}, true
}

func msTime(created sql.NullFloat64, fallback sql.NullInt64) time.Time {
	if created.Valid {
		if t, ok := EpochTime(created.Float64); ok {
			return t
		}
	}
	if fallback.Valid {
		if t, ok := EpochTime(float64(fallback.Int64)); ok {
			return t
		}
	}
	return time.Time{}
}

// ScanOpenCodeDB reads assistant usage from an OpenCode-family database, read-only.
//
// Mirrors CodexBar's OpenCode readers: legacy `message` rows use their `step-finish` parts
// when present (one row per step) and fall back to the message totals; v2 `session_message`
// rows are added only for message ids the legacy tables didn't already cover.
func ScanOpenCodeDB(ctx context.Context, path string) ([]OpenCodeRow, error) {
	if path == "" || !Exists(path) {
		return nil, nil
	}
	db, err := OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	hasMessage := HasTable(ctx, db, "message")
	hasPart := HasTable(ctx, db, "part")
	hasV2 := HasTable(ctx, db, "session_message")
	hasSession := HasTable(ctx, db, "session")
	hasSessionV2 := HasTable(ctx, db, "session_v2")
	if !hasMessage && !hasV2 {
		return nil, fmt.Errorf("opencode db: no message tables")
	}

	var rows []OpenCodeRow
	covered := map[string]bool{}

	if hasMessage {
		dirExpr, join := "''", ""
		if hasSession {
			dirExpr, join = "s.directory", "LEFT JOIN session s ON s.id = m.session_id"
		}
		q := `SELECT m.id, m.time_created,
			COALESCE(json_extract(m.data,'$.providerID'),''),
			COALESCE(json_extract(m.data,'$.modelID'),''),
			CAST(json_extract(m.data,'$.time.created') AS REAL),
			CAST(json_extract(m.data,'$.cost') AS REAL),
			CASE WHEN json_type(m.data,'$.tokens')='object' THEN json_extract(m.data,'$.tokens') END,
			COALESCE(json_extract(m.data,'$.path.cwd'), json_extract(m.data,'$.path.root'), ` + dirExpr + `, '')
			FROM message m ` + join + `
			WHERE json_valid(m.data) AND json_extract(m.data,'$.role')='assistant'`
		type msg struct {
			row OpenCodeRow
			ok  bool
		}
		msgs := map[string]*msg{}
		var order []string
		r, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("opencode db messages: %w", err)
		}
		for r.Next() {
			var id, prov, model, dir string
			var tc sql.NullInt64
			var created, cost sql.NullFloat64
			var tokens sql.NullString
			if err := r.Scan(&id, &tc, &prov, &model, &created, &cost, &tokens, &dir); err != nil {
				continue
			}
			t, ok := parseOCTokens(tokens)
			row := OpenCodeRow{ID: id, ProviderID: prov, Model: model, Time: msTime(created, tc), Tokens: t, Dir: dir}
			if cost.Valid && cost.Float64 > 0 {
				row.Cost = cost.Float64
			}
			msgs[id] = &msg{row: row, ok: ok || cost.Valid}
			order = append(order, id)
		}
		r.Close()

		withParts := map[string]bool{}
		if hasPart && len(msgs) > 0 {
			pq := `SELECT p.id, p.message_id, p.time_created,
				CAST(json_extract(p.data,'$.time.created') AS REAL),
				CAST(json_extract(p.data,'$.cost') AS REAL),
				CASE WHEN json_type(p.data,'$.tokens')='object' THEN json_extract(p.data,'$.tokens') END
				FROM part p
				WHERE json_valid(p.data) AND json_extract(p.data,'$.type')='step-finish'`
			pr, err := db.QueryContext(ctx, pq)
			if err == nil {
				for pr.Next() {
					var pid, mid string
					var tc sql.NullInt64
					var created, cost sql.NullFloat64
					var tokens sql.NullString
					if err := pr.Scan(&pid, &mid, &tc, &created, &cost, &tokens); err != nil {
						continue
					}
					m := msgs[mid]
					if m == nil {
						continue
					}
					t, ok := parseOCTokens(tokens)
					if !ok && !cost.Valid {
						continue
					}
					row := m.row
					row.PartID = pid
					row.Tokens = t
					row.Cost = 0
					if cost.Valid && cost.Float64 > 0 {
						row.Cost = cost.Float64
					}
					if ts := msTime(created, tc); !ts.IsZero() {
						row.Time = ts
					}
					rows = append(rows, row)
					withParts[mid] = true
				}
				pr.Close()
			}
		}
		for _, id := range order {
			m := msgs[id]
			if withParts[id] {
				covered[id] = true
				continue
			}
			if m.ok && (m.row.Tokens.Total() > 0 || m.row.Cost > 0) {
				rows = append(rows, m.row)
				covered[id] = true
			}
		}
	}

	if hasV2 {
		dirExpr, join := "''", ""
		switch {
		case hasSessionV2 && hasSession:
			dirExpr = "COALESCE(v2.directory, s1.directory, '')"
			join = "LEFT JOIN session_v2 v2 ON v2.id = sm.session_id LEFT JOIN session s1 ON s1.id = sm.session_id"
		case hasSessionV2:
			dirExpr, join = "COALESCE(v2.directory,'')", "LEFT JOIN session_v2 v2 ON v2.id = sm.session_id"
		case hasSession:
			dirExpr, join = "COALESCE(s1.directory,'')", "LEFT JOIN session s1 ON s1.id = sm.session_id"
		}
		q := `SELECT sm.id, sm.time_created,
			COALESCE(json_extract(sm.data,'$.model.providerID'),''),
			COALESCE(json_extract(sm.data,'$.model.id'),''),
			CAST(json_extract(sm.data,'$.time.created') AS REAL),
			CAST(json_extract(sm.data,'$.cost') AS REAL),
			CASE WHEN json_type(sm.data,'$.tokens')='object' THEN json_extract(sm.data,'$.tokens') END,
			` + dirExpr + `
			FROM session_message sm ` + join + `
			WHERE sm.type IN ('assistant','compaction') AND json_valid(sm.data)`
		r, err := db.QueryContext(ctx, q)
		if err != nil {
			return rows, fmt.Errorf("opencode db session_message: %w", err)
		}
		for r.Next() {
			var id, prov, model, dir string
			var tc sql.NullInt64
			var created, cost sql.NullFloat64
			var tokens sql.NullString
			if err := r.Scan(&id, &tc, &prov, &model, &created, &cost, &tokens, &dir); err != nil {
				continue
			}
			if covered[id] {
				continue
			}
			t, ok := parseOCTokens(tokens)
			if !ok && !cost.Valid {
				continue
			}
			row := OpenCodeRow{ID: id, ProviderID: prov, Model: model, Time: msTime(created, tc), Tokens: t, Dir: dir}
			if cost.Valid && cost.Float64 > 0 {
				row.Cost = cost.Float64
			}
			if row.Tokens.Total() == 0 && row.Cost == 0 {
				continue
			}
			rows = append(rows, row)
		}
		r.Close()
	}
	return rows, nil
}

// OpenCodeEvents converts rows accepted by keep into UsageEvents for provider id.
func OpenCodeEvents(provider string, rows []OpenCodeRow, keep func(OpenCodeRow) bool) []core.UsageEvent {
	return OpenCodeEventsPriced(provider, rows, keep, nil)
}

// OpenCodeEventsPriced is OpenCodeEvents with an optional live price override for
// models the embedded table may not know. price must return the rate in effect at the
// given time, not simply the current one. A row's recorded cost still wins.
func OpenCodeEventsPriced(provider string, rows []OpenCodeRow, keep func(OpenCodeRow) bool, price func(model string, at time.Time) (pricing.Price, bool)) []core.UsageEvent {
	var out []core.UsageEvent
	for _, r := range rows {
		if keep != nil && !keep(r) {
			continue
		}
		if r.Time.IsZero() {
			continue
		}
		model := r.Model
		if model == "" {
			model = "unknown"
		}
		key := provider + ":" + r.ID
		if r.PartID != "" {
			key += ":" + r.PartID
		}
		cost := CostOf(PricingProvider(r.ProviderID, provider), model, r.Time, r.Tokens, r.Cost)
		if price != nil && !(r.Cost > 0) {
			if p, ok := price(model, r.Time); ok {
				cost = p.Cost(r.Tokens)
			}
		}
		out = append(out, core.UsageEvent{
			Provider:  provider,
			Model:     model,
			Project:   core.ProjectName(r.Dir),
			Time:      r.Time,
			Source:    core.SourceLocalLog,
			Tokens:    r.Tokens,
			Requests:  1,
			CostUSD:   cost,
			DedupeKey: key,
		})
	}
	return out
}

// OpenCodeCredential is an active row from the v2 `credential` table.
type OpenCodeCredential struct {
	Integration string
	Type        string // "key" | "oauth" | "api"
	Key         string
	Access      string
	Expires     float64 // ms epoch
}

// ReadOpenCodeCredentials returns active credentials for the given integration ids,
// in the order of ids. The database is opened read-only; tokens are never refreshed.
func ReadOpenCodeCredentials(ctx context.Context, path string, ids ...string) ([]OpenCodeCredential, bool) {
	if path == "" || !Exists(path) {
		return nil, false
	}
	db, err := OpenReadOnly(path)
	if err != nil {
		return nil, false
	}
	defer db.Close()
	if !HasTable(ctx, db, "credential") {
		return nil, false
	}
	var out []OpenCodeCredential
	for _, id := range ids {
		r, err := db.QueryContext(ctx, `SELECT value FROM credential WHERE active = 1 AND integration_id = ? ORDER BY time_updated DESC`, id)
		if err != nil {
			continue
		}
		for r.Next() {
			var v string
			if r.Scan(&v) != nil {
				continue
			}
			var c struct {
				Type    string  `json:"type"`
				Key     string  `json:"key"`
				Access  string  `json:"access"`
				Expires float64 `json:"expires"`
			}
			if json.Unmarshal([]byte(v), &c) != nil {
				continue
			}
			out = append(out, OpenCodeCredential{Integration: id, Type: c.Type, Key: strings.TrimSpace(c.Key), Access: strings.TrimSpace(c.Access), Expires: c.Expires})
		}
		r.Close()
	}
	return out, true
}

// Token returns the usable bearer token from a credential (oauth must be unexpired).
func (c OpenCodeCredential) Token(now time.Time) string {
	switch c.Type {
	case "key", "api":
		return c.Key
	case "oauth":
		if c.Expires > 0 && c.Expires/1000 <= float64(now.Unix()) {
			return ""
		}
		return c.Access
	}
	return ""
}

// OpenCodeHasGo is a fast (≤40ms) check for OpenCode Go evidence in the database:
// an active `opencode-go` credential or any `opencode-go` assistant row.
func OpenCodeHasGo(path string) bool {
	if path == "" || !Exists(path) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	db, err := OpenReadOnly(path)
	if err != nil {
		return false
	}
	defer db.Close()
	var n int
	for _, q := range []string{
		`SELECT 1 FROM credential WHERE active = 1 AND integration_id = 'opencode-go' LIMIT 1`,
		`SELECT 1 FROM message WHERE instr(data, '"opencode-go"') > 0 LIMIT 1`,
		`SELECT 1 FROM session_message WHERE instr(data, '"opencode-go"') > 0 LIMIT 1`,
	} {
		if db.QueryRowContext(ctx, q).Scan(&n) == nil && n == 1 {
			return true
		}
	}
	return false
}
