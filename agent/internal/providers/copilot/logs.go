package copilot

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

// normalize turns OpenAI-style counts (prompt includes cached reads, completion includes
// reasoning) into Tally's disjoint buckets.
func normalize(input, output, cacheRead, cacheWrite, reasoning int64) core.Tokens {
	if cacheRead > 0 && input >= cacheRead {
		input -= cacheRead
	}
	out, reas := kit.SplitReasoning(output, reasoning)
	return core.Tokens{Input: input, Output: out, CacheRead: cacheRead, CacheWrite: cacheWrite, Reasoning: reas}
}

func event(model, project, dedupe string, t core.Tokens, requests int, ts any) (core.UsageEvent, bool) {
	when, ok := kit.ParseTime(ts)
	if !ok || t.Total() == 0 {
		return core.UsageEvent{}, false
	}
	if model == "" {
		model = "unknown"
	}
	if requests <= 0 {
		requests = 1
	}
	return core.UsageEvent{
		Provider: id, Model: model, Project: project, Time: when, Source: core.SourceLocalLog,
		Tokens: t, Requests: requests, CostUSD: kit.CostOf(id, model, when, t, 0), DedupeKey: dedupe,
	}, true
}

func collectLogs(ctx context.Context, env *core.Env, dir string) ([]core.UsageEvent, error) {
	dbEvents, dbSessions, dbErr := readStore(ctx, filepath.Join(dir, "session-store.db"))
	out := kit.FilterSince(env, dbEvents)

	stateDir := filepath.Join(dir, "session-state")
	ents, _ := os.ReadDir(stateDir)
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		if ctx.Err() != nil {
			break
		}
		if !e.IsDir() || dbSessions[e.Name()] {
			continue
		}
		f := filepath.Join(stateDir, e.Name(), "events.jsonl")
		st, err := os.Stat(f)
		if err != nil || (!env.Since.IsZero() && st.ModTime().Before(env.Since)) {
			continue
		}
		evs, err := kit.CachedEvents(env, f, func() ([]core.UsageEvent, error) {
			fh, err := os.Open(f)
			if err != nil {
				return nil, err
			}
			defer fh.Close()
			return parseEvents(fh, e.Name())
		})
		if err == nil {
			out = append(out, kit.FilterSince(env, evs)...)
		}
	}
	return out, dbErr
}

// readStore reads assistant_usage_events (one row per model call) from the CLI's session store.
func readStore(ctx context.Context, path string) ([]core.UsageEvent, map[string]bool, error) {
	sessions := map[string]bool{}
	if !kit.Exists(path) {
		return nil, sessions, nil
	}
	db, err := kit.OpenReadOnly(path)
	if err != nil {
		return nil, sessions, err
	}
	defer db.Close()
	if !kit.HasTable(ctx, db, "assistant_usage_events") {
		return nil, sessions, nil
	}
	cwdExpr, join := "''", ""
	if kit.HasTable(ctx, db, "sessions") {
		cwdExpr, join = "COALESCE(s.cwd,'')", "LEFT JOIN sessions s ON s.id = e.session_id"
	}
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.session_id, COALESCE(e.model,''),
		COALESCE(e.input_tokens,0), COALESCE(e.output_tokens,0), COALESCE(e.cache_read_tokens,0),
		COALESCE(e.cache_write_tokens,0), COALESCE(e.reasoning_tokens,0), COALESCE(e.created_at,''), `+cwdExpr+`
		FROM assistant_usage_events e `+join)
	if err != nil {
		return nil, sessions, err
	}
	defer rows.Close()
	var out []core.UsageEvent
	for rows.Next() {
		var rid int64
		var sid, model, created, cwd string
		var in, outT, cr, cw, rs sql.NullInt64
		if rows.Scan(&rid, &sid, &model, &in, &outT, &cr, &cw, &rs, &created, &cwd) != nil {
			continue
		}
		sessions[sid] = true
		t := normalize(in.Int64, outT.Int64, cr.Int64, cw.Int64, rs.Int64)
		if ev, ok := event(model, core.ProjectName(cwd), "copilot:db:"+strconv.FormatInt(rid, 10), t, 1, created); ok {
			out = append(out, ev)
		}
	}
	return out, sessions, rows.Err()
}

// parseEvents parses a Copilot CLI events.jsonl.
func parseEvents(r io.Reader, sessionDir string) ([]core.UsageEvent, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	sessionID, cwd, model := sessionDir, "", ""
	var usage []core.UsageEvent
	var lastShutdown map[string]any
	var lastShutdownTS any
	for sc.Scan() {
		var o map[string]any
		if json.Unmarshal(sc.Bytes(), &o) != nil {
			continue
		}
		data := kit.Map(o["data"])
		switch kit.Str(o["type"]) {
		case "session.start", "session.resume":
			if s := kit.Str(data["sessionId"]); s != "" {
				sessionID = s
			}
			if c := kit.Str(kit.Get(data, "context", "cwd")); c != "" {
				cwd = c
			}
			if m := kit.Str(data["selectedModel"]); m != "" {
				model = m
			}
		case "session.model_change":
			if m := kit.Str(data["newModel"]); m != "" {
				model = m
			}
		case "assistant.usage":
			m := kit.FirstStr(data, "model")
			if m == "" {
				m = model
			}
			t := normalize(kit.IntOr(data["inputTokens"]), kit.IntOr(data["outputTokens"]), kit.IntOr(data["cacheReadTokens"]),
				kit.IntOr(data["cacheWriteTokens"]), kit.IntOr(data["reasoningTokens"]))
			key := ""
			if eid := kit.Str(o["id"]); eid != "" {
				key = "copilot:" + sessionID + ":" + eid
			}
			if ev, ok := event(m, core.ProjectName(cwd), key, t, 1, o["timestamp"]); ok {
				usage = append(usage, ev)
			}
		case "session.shutdown":
			lastShutdown = kit.Map(data["modelMetrics"])
			lastShutdownTS = o["timestamp"]
		}
	}
	if len(usage) > 0 || lastShutdown == nil {
		return usage, sc.Err()
	}
	// Older CLI builds only persist per-model totals at shutdown.
	models := make([]string, 0, len(lastShutdown))
	for m := range lastShutdown {
		models = append(models, m)
	}
	sort.Strings(models)
	for _, m := range models {
		mm := kit.Map(lastShutdown[m])
		u := kit.Map(mm["usage"])
		t := normalize(kit.IntOr(u["inputTokens"]), kit.IntOr(u["outputTokens"]), kit.IntOr(u["cacheReadTokens"]),
			kit.IntOr(u["cacheWriteTokens"]), kit.IntOr(u["reasoningTokens"]))
		req := int(kit.IntOr(kit.Get(mm, "requests", "count")))
		if ev, ok := event(m, core.ProjectName(cwd), "copilot:"+sessionID+":shutdown:"+m, t, req, lastShutdownTS); ok {
			usage = append(usage, ev)
		}
	}
	return usage, sc.Err()
}
