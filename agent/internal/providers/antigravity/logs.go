package antigravity

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

// collectLogs reads Antigravity conversation SQLite DBs and extracts per-turn token
// usage events. See conversationDBRoots for where they live.
func collectLogs(ctx context.Context, env *core.Env) []core.UsageEvent {
	home := idekit.Home(env)
	if home == "" {
		return nil
	}
	roots := conversationDBRoots(home)
	paths := discoverDBs(roots, env.Since)
	if len(paths) == 0 {
		return nil
	}

	var out []core.UsageEvent
	seen := map[string]bool{}
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		var evs []core.UsageEvent
		var err error
		if env.Cache != nil && !idekit.Exists(p+"-wal") {
			evs, err = env.Cache.Events(p, func() ([]core.UsageEvent, error) {
				return parseConversationDB(p)
			})
		} else {
			evs, err = parseConversationDB(p)
		}
		if err != nil {
			idekit.Logf(env, "antigravity: skipping %s: %v", filepath.Base(p), err)
			continue
		}
		for _, ev := range evs {
			if !env.Since.IsZero() && ev.Time.Before(env.Since) {
				continue
			}
			if ev.DedupeKey != "" {
				if seen[ev.DedupeKey] {
					continue
				}
				seen[ev.DedupeKey] = true
			}
			out = append(out, ev)
		}
	}
	return out
}

// geminiDirs are the directories agy / the Antigravity language server keep their
// app-data dirs in: ~/.gemini, plus each private --gemini-dir that T3 Code gives the
// `agy acp` it runs (~/.t3/userdata/providers/antigravity/<hash>).
func geminiDirs(home string) []string {
	dirs := []string{filepath.Join(home, ".gemini")}
	t3, _ := filepath.Glob(filepath.Join(home, ".t3", "userdata", "providers", "antigravity", "*"))
	sort.Strings(t3)
	return append(dirs, t3...)
}

// conversationDBRoots lists the directories holding conversation DBs. In every gemini
// dir each app-data dir keeps its own conversations/: antigravity (desktop app / IDE),
// antigravity-cli (`agy`), antigravity-acp (`agy acp`, used by editors such as T3 Code
// and Zed), so any antigravity* app-data dir is read. Older desktop builds also kept
// DBs directly in antigravity/.
func conversationDBRoots(home string) []string {
	var candidates []string
	for _, g := range geminiDirs(home) {
		candidates = append(candidates,
			filepath.Join(g, "antigravity-cli", "conversations"),
			filepath.Join(g, "antigravity", "conversations"),
			filepath.Join(g, "antigravity"),
		)
		more, _ := filepath.Glob(filepath.Join(g, "antigravity*", "conversations"))
		sort.Strings(more)
		candidates = append(candidates, more...)
	}
	seen := map[string]bool{}
	var roots []string
	for _, dir := range candidates {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			resolved = filepath.Clean(dir)
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		roots = append(roots, dir)
	}
	return roots
}

func discoverDBs(roots []string, since time.Time) []string {
	seen := map[string]bool{}
	var paths []string
	for _, dir := range roots {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || strings.HasPrefix(name, ".") || strings.ToLower(filepath.Ext(name)) != ".db" {
				continue
			}
			full := filepath.Join(dir, name)
			resolved, err := filepath.EvalSymlinks(full)
			if err != nil {
				resolved = filepath.Clean(full)
			}
			if seen[resolved] {
				continue
			}
			seen[resolved] = true
			if !since.IsZero() && dbOlderThan(full, since) {
				continue
			}
			paths = append(paths, full)
		}
	}
	sort.Strings(paths)
	return paths
}

func dbOlderThan(path string, since time.Time) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	newest := st.ModTime()
	if wst, err := os.Stat(path + "-wal"); err == nil && wst.ModTime().After(newest) {
		newest = wst.ModTime()
	}
	return newest.Before(since)
}

type parsedTurn struct {
	row        int64
	stepUUID   string
	model      string
	label      string
	hasUsage   bool
	tokens     core.Tokens
	botID      string
	responseID string
	ts         time.Time
}

type stepMeta struct {
	row      int64
	stepUUID string
	botID    string
	ts       time.Time
}

func parseConversationDB(path string) ([]core.UsageEvent, error) {
	db, cleanup, err := idekit.OpenSQLiteRO(path)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if !hasTable(db, "gen_metadata") {
		return nil, nil
	}

	session := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	project := readTrajectoryProject(db)

	rows, err := db.Query("SELECT idx, data FROM gen_metadata ORDER BY idx")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var turns []parsedTurn
	needSteps := false
	labelModel := map[string]string{}
	labelConflict := map[string]bool{}
	botIDUses := map[string]int{}
	stepOccurrences := map[string][]int64{}

	for rows.Next() {
		var idx int64
		var blob []byte
		if err := rows.Scan(&idx, &blob); err != nil {
			return nil, err
		}
		if idx < 0 || len(blob) == 0 {
			continue
		}
		t, ok := parseTurnBlob(idx, blob)
		if !ok {
			continue
		}
		if t.label != "" && t.model != "" {
			if prev, exists := labelModel[t.label]; exists && prev != t.model {
				labelConflict[t.label] = true
			} else {
				labelModel[t.label] = t.model
			}
		}
		if t.botID != "" {
			botIDUses[t.botID]++
		}
		if t.stepUUID != "" {
			stepOccurrences[t.stepUUID] = append(stepOccurrences[t.stepUUID], idx)
		}
		if t.hasUsage && t.ts.IsZero() && t.stepUUID != "" {
			needSteps = true
		}
		turns = append(turns, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var steps stepLookup
	if needSteps && hasTable(db, "steps") {
		steps, err = readStepLookup(db)
		if err != nil {
			return nil, err
		}
	}

	// Build occurrence offsets per stepUUID for positional fallback when botID isn't unique.
	occurrenceOffsets := map[string]map[int64]int{}
	for suuid, idxs := range stepOccurrences {
		m := make(map[int64]int, len(idxs))
		for pos, idx := range idxs {
			m[idx] = pos
		}
		occurrenceOffsets[suuid] = m
	}

	var events []core.UsageEvent
	seenResp := map[string]bool{}
	for _, t := range turns {
		if !t.hasUsage {
			continue
		}
		ts := t.ts
		if ts.IsZero() {
			ts = recoverTurnTimestamp(t, steps, botIDUses, occurrenceOffsets)
		}
		if ts.IsZero() {
			continue
		}
		if t.responseID != "" {
			if seenResp[t.responseID] {
				continue
			}
			seenResp[t.responseID] = true
		}

		model := t.model
		if model == "" && t.label != "" && !labelConflict[t.label] {
			model = labelModel[t.label]
		}
		if model == "" {
			model = "unknown"
		}

		dedupeKey := fmt.Sprintf("%s:row:%d", session, t.row)
		if t.responseID != "" {
			dedupeKey = session + ":" + t.responseID
		}

		events = append(events, core.UsageEvent{
			Provider:  id,
			Model:     model,
			Project:   project,
			Time:      ts,
			Source:    core.SourceLocalLog,
			Tokens:    t.tokens,
			Requests:  1,
			CostUSD:   estimateCost(model, ts, t.tokens),
			DedupeKey: dedupeKey,
		})
	}
	return events, nil
}

func hasTable(db *sql.DB, name string) bool {
	var one int
	err := db.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name=? LIMIT 1", name).Scan(&one)
	return err == nil
}

func readTrajectoryProject(db *sql.DB) string {
	if !hasTable(db, "trajectory_metadata_blob") {
		return ""
	}
	var blob []byte
	if err := db.QueryRow("SELECT data FROM trajectory_metadata_blob WHERE id='main' LIMIT 1").Scan(&blob); err != nil || len(blob) == 0 {
		return ""
	}
	fields, err := idekit.ProtoDecode(blob)
	if err != nil {
		return ""
	}
	for _, f := range fields {
		if f.Num == 7 && f.Wire == 2 {
			if p := projectFromURI(string(f.Bytes)); p != "" {
				return p
			}
		}
	}
	return ""
}

func projectFromURI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "file://") {
		if u, err := url.Parse(raw); err == nil && u.Path != "" {
			raw = u.Path
		} else {
			raw = strings.TrimPrefix(raw, "file://")
		}
	}
	return core.ProjectName(raw)
}

func parseTurnBlob(row int64, blob []byte) (parsedTurn, bool) {
	fields, err := idekit.ProtoDecode(blob)
	if err != nil {
		return parsedTurn{}, false
	}
	t := parsedTurn{row: row}
	foundChat := false
	for _, f := range fields {
		switch {
		case f.Num == 1 && f.Wire == 2:
			foundChat = true
			if !parseChatFields(f.Bytes, &t) {
				return parsedTurn{}, false
			}
		case f.Num == 4 && f.Wire == 2:
			t.stepUUID = strings.TrimSpace(string(f.Bytes))
		}
	}
	return t, foundChat
}

func parseChatFields(b []byte, t *parsedTurn) bool {
	fields, err := idekit.ProtoDecode(b)
	if err != nil {
		return false
	}
	for _, f := range fields {
		switch {
		case f.Num == 4 && f.Wire == 2:
			if !parseUsageFields(f.Bytes, t) {
				return false
			}
			t.hasUsage = true
		case f.Num == 9 && f.Wire == 2:
			if ts, ok := parseGenerationTimestamp(f.Bytes); ok {
				t.ts = ts
			}
		case f.Num == 19 && f.Wire == 2:
			t.model = strings.TrimSpace(string(f.Bytes))
		case f.Num == 21 && f.Wire == 2:
			t.label = strings.TrimSpace(string(f.Bytes))
		}
	}
	return true
}

func parseUsageFields(b []byte, t *parsedTurn) bool {
	fields, err := idekit.ProtoDecode(b)
	if err != nil {
		return false
	}
	for _, f := range fields {
		switch {
		case f.Num == 2 && f.Wire == 0:
			t.tokens.Input = int64(f.Varint)
		case f.Num == 5 && f.Wire == 0:
			t.tokens.CacheRead = int64(f.Varint)
		case f.Num == 7 && f.Wire == 2:
			t.botID = strings.TrimSpace(string(f.Bytes))
		case f.Num == 9 && f.Wire == 0:
			t.tokens.Reasoning = int64(f.Varint)
		case f.Num == 10 && f.Wire == 0:
			t.tokens.Output = int64(f.Varint)
		case f.Num == 11 && f.Wire == 2:
			t.responseID = strings.TrimSpace(string(f.Bytes))
		}
	}
	return true
}

func parseGenerationTimestamp(b []byte) (time.Time, bool) {
	fields, err := idekit.ProtoDecode(b)
	if err != nil {
		return time.Time{}, false
	}
	var out time.Time
	for _, f := range fields {
		if f.Num == 4 && f.Wire == 2 {
			if ts, ok := parseTimestampMsg(f.Bytes); ok {
				out = ts
			}
		}
	}
	return out, !out.IsZero()
}

func parseTimestampMsg(b []byte) (time.Time, bool) {
	fields, err := idekit.ProtoDecode(b)
	if err != nil {
		return time.Time{}, false
	}
	var sec, nanos int64
	for _, f := range fields {
		switch {
		case f.Num == 1 && f.Wire == 0:
			sec = int64(f.Varint)
		case f.Num == 2 && f.Wire == 0:
			nanos = int64(f.Varint)
		}
	}
	// Sanity bounds: 2000-01-01 through 9999-12-31, valid nanos.
	if sec <= 0 || sec > 253402300799 || nanos < 0 || nanos > 999999999 {
		return time.Time{}, false
	}
	return time.Unix(sec, nanos).UTC(), true
}

type stepLookup struct {
	byBotID       map[string]stepMeta
	ambiguousBots map[string]bool
	byStepUUID    map[string][]time.Time
}

func readStepLookup(db *sql.DB) (stepLookup, error) {
	res := stepLookup{
		byBotID:       map[string]stepMeta{},
		ambiguousBots: map[string]bool{},
		byStepUUID:    map[string][]time.Time{},
	}
	rows, err := db.Query("SELECT idx, metadata FROM steps ORDER BY idx")
	if err != nil {
		return res, err
	}
	defer rows.Close()

	for rows.Next() {
		var idx int64
		var blob []byte
		if err := rows.Scan(&idx, &blob); err != nil {
			return res, err
		}
		if idx < 0 || len(blob) == 0 {
			continue
		}
		sm, ok := parseStepMetadataBlob(idx, blob)
		if !ok {
			continue
		}
		if sm.botID != "" && !res.ambiguousBots[sm.botID] {
			if sm.stepUUID == "" || sm.ts.IsZero() {
				delete(res.byBotID, sm.botID)
				res.ambiguousBots[sm.botID] = true
			} else if prev, exists := res.byBotID[sm.botID]; exists {
				if prev.stepUUID != sm.stepUUID || !prev.ts.Equal(sm.ts) {
					delete(res.byBotID, sm.botID)
					res.ambiguousBots[sm.botID] = true
				}
			} else {
				res.byBotID[sm.botID] = sm
			}
		}
		if sm.stepUUID != "" && !sm.ts.IsZero() {
			res.byStepUUID[sm.stepUUID] = append(res.byStepUUID[sm.stepUUID], sm.ts)
		}
	}
	return res, rows.Err()
}

func parseStepMetadataBlob(row int64, b []byte) (stepMeta, bool) {
	fields, err := idekit.ProtoDecode(b)
	if err != nil {
		return stepMeta{}, false
	}
	sm := stepMeta{row: row}
	for _, f := range fields {
		switch {
		case f.Num == 1 && f.Wire == 2:
			if ts, ok := parseTimestampMsg(f.Bytes); ok {
				sm.ts = ts
			}
		case f.Num == 9 && f.Wire == 2:
			if sub, err := idekit.ProtoDecode(f.Bytes); err == nil {
				for _, sf := range sub {
					if sf.Num == 7 && sf.Wire == 2 {
						sm.botID = strings.TrimSpace(string(sf.Bytes))
					}
				}
			}
		case f.Num == 12 && f.Wire == 2:
			sm.stepUUID = strings.TrimSpace(string(f.Bytes))
		}
	}
	return sm, true
}

func recoverTurnTimestamp(
	t parsedTurn,
	steps stepLookup,
	botIDUses map[string]int,
	occurrenceOffsets map[string]map[int64]int,
) time.Time {
	if t.botID != "" && !steps.ambiguousBots[t.botID] {
		if exact, ok := steps.byBotID[t.botID]; ok {
			if exact.stepUUID != t.stepUUID {
				return time.Time{}
			}
			if botIDUses[t.botID] == 1 {
				return exact.ts
			}
		}
	}
	list := steps.byStepUUID[t.stepUUID]
	if len(list) == 0 {
		return time.Time{}
	}
	if len(list) == 1 {
		return list[0]
	}
	if pos, ok := occurrenceOffsets[t.stepUUID][t.row]; ok && pos < len(list) {
		return list[pos]
	}
	return time.Time{}
}

var pricingAliases = map[string]string{
	"gemini-pro-default":         "gemini-3.1-pro-preview",
	"gemini-pro-agent":           "gemini-3.1-pro-preview",
	"gemini-3.1-pro":             "gemini-3.1-pro-preview",
	"gemini-3.1-pro-high":        "gemini-3.1-pro-preview",
	"gemini-3.1-pro-low":         "gemini-3.1-pro-preview",
	"gemini-3.7-flash-safety-le": "gemini-3.7-flash",
	"gpt-oss-120b-medium":        "gpt-oss-120b-maas",
}

func estimateCost(model string, at time.Time, tokens core.Tokens) float64 {
	lower := strings.ToLower(strings.TrimSpace(model))
	if alias, ok := pricingAliases[lower]; ok {
		if c := pricing.CostAt(id, alias, at, tokens); c > 0 {
			return c
		}
	}
	if c := pricing.CostAt(id, model, at, tokens); c > 0 {
		return c
	}
	for _, suf := range []string{"-tiered", "-low", "-thinking"} {
		if strings.HasSuffix(lower, suf) {
			base := strings.TrimSpace(model[:len(model)-len(suf)])
			if alias, ok := pricingAliases[strings.ToLower(base)]; ok {
				if c := pricing.CostAt(id, alias, at, tokens); c > 0 {
					return c
				}
			}
			if c := pricing.CostAt(id, base, at, tokens); c > 0 {
				return c
			}
		}
	}
	return 0
}
