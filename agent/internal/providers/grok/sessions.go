package grok

// Local Grok Build CLI usage. `grok` persists every session under
// ~/.grok/sessions/<url-encoded cwd>/<session id>/. Two files carry per-turn usage:
//
//   - updates.jsonl: the ACP update stream; each `turn_completed` update has the turn's
//     usage (full prompt tokens incl. cache, output incl. reasoning, model calls,
//     costUsdTicks = 1e-10 USD) with a per-model breakdown. Present for every session,
//     including ones that never wrote usage.json.
//   - usage.json: the same turns (`grok usage <id>`), used only when updates.jsonl has none.
//
// Subagents run as their own sessions (listed in <parent>/subagents/*/meta.json). A
// parent turn's usage already includes subagents that finished before that turn ended,
// so such child sessions are skipped; background subagents that outlive the launching
// turn are not in any parent turn and are counted from their own session.
import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

func sessionsDir(env *core.Env) string { return filepath.Join(filepath.Dir(authFile(env)), "sessions") }

type usageCounts struct {
	InputTokens         int64            `json:"inputTokens"`
	OutputTokens        int64            `json:"outputTokens"`
	CachedReadTokens    int64            `json:"cachedReadTokens"`
	CacheCreationTokens int64            `json:"cacheCreationTokens"`
	ReasoningTokens     int64            `json:"reasoningTokens"`
	ModelCalls          int64            `json:"modelCalls"`
	CostUsdTicks        float64          `json:"costUsdTicks"`
	PrimaryModelID      string           `json:"primaryModelId"`
	ModelUsage          map[string]usage `json:"modelUsage"`
}

type usage struct {
	InputTokens         int64   `json:"inputTokens"`
	OutputTokens        int64   `json:"outputTokens"`
	CachedReadTokens    int64   `json:"cachedReadTokens"`
	CacheCreationTokens int64   `json:"cacheCreationTokens"`
	ReasoningTokens     int64   `json:"reasoningTokens"`
	ModelCalls          int64   `json:"modelCalls"`
	CostUsdTicks        float64 `json:"costUsdTicks"`
}

// turnEvents converts one turn into one event per model.
func turnEvents(sid, ref, project string, at time.Time, u usageCounts) []core.UsageEvent {
	per := u.ModelUsage
	if len(per) == 0 {
		model := strings.TrimSpace(u.PrimaryModelID)
		if model == "" {
			model = "grok"
		}
		per = map[string]usage{model: {u.InputTokens, u.OutputTokens, u.CachedReadTokens, u.CacheCreationTokens,
			u.ReasoningTokens, u.ModelCalls, u.CostUsdTicks}}
	}
	models := make([]string, 0, len(per))
	for m := range per {
		models = append(models, m)
	}
	sort.Strings(models)
	var out []core.UsageEvent
	for _, m := range models {
		x := per[m]
		// inputTokens is the full prompt (cache read + creation included); output includes reasoning.
		tok := core.Tokens{
			Input:      max(0, x.InputTokens-x.CachedReadTokens-x.CacheCreationTokens),
			CacheRead:  x.CachedReadTokens,
			CacheWrite: x.CacheCreationTokens,
		}
		tok.Output, tok.Reasoning = kit.SplitReasoning(x.OutputTokens, x.ReasoningTokens)
		if tok.Total() == 0 && x.ModelCalls == 0 {
			continue
		}
		out = append(out, core.UsageEvent{
			Provider: id, Model: m, Project: project, Time: at, Source: core.SourceLocalLog,
			Tokens: tok, Requests: int(x.ModelCalls), CostUSD: kit.CostOf(id, m, at, tok, x.CostUsdTicks/1e10),
			DedupeKey: "grok:" + sid + ":" + ref + ":" + m,
		})
	}
	return out
}

// parseUpdates reads turn_completed usage from a session's updates.jsonl.
func parseUpdates(path, sid, project string) ([]core.UsageEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd := bufio.NewReaderSize(f, 1<<20)
	marker := []byte(`"turn_completed"`)
	var out []core.UsageEvent
	n := 0
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, marker) {
			var o struct {
				Timestamp json.Number `json:"timestamp"`
				Params    struct {
					Update struct {
						SessionUpdate string       `json:"sessionUpdate"`
						PromptID      string       `json:"prompt_id"`
						Usage         *usageCounts `json:"usage"`
					} `json:"update"`
				} `json:"params"`
			}
			if json.Unmarshal(line, &o) == nil && o.Params.Update.SessionUpdate == "turn_completed" && o.Params.Update.Usage != nil {
				n++
				ts, _ := o.Timestamp.Float64()
				if at, ok := kit.EpochTime(ts); ok {
					ref := o.Params.Update.PromptID
					if ref == "" {
						ref = "u" + strconv.Itoa(n)
					}
					out = append(out, turnEvents(sid, ref, project, at, *o.Params.Update.Usage)...)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, err
		}
	}
}

// parseUsageJSON reads the per-turn ledger `grok usage` prints.
func parseUsageJSON(path, sid, project string) ([]core.UsageEvent, error) {
	var doc struct {
		Turns []struct {
			TurnNumber int    `json:"turnNumber"`
			EndedAt    string `json:"endedAt"`
			usageCounts
		} `json:"turns"`
	}
	if err := kit.ReadJSON(path, &doc); err != nil {
		return nil, err
	}
	var out []core.UsageEvent
	for _, t := range doc.Turns {
		at, ok := kit.ParseTime(t.EndedAt)
		if !ok {
			continue
		}
		out = append(out, turnEvents(sid, "t"+strconv.Itoa(t.TurnNumber), project, at, t.usageCounts)...)
	}
	return out, nil
}

type subagent struct {
	parent, child      string
	started, completed time.Time
}

func readSubagents(sessionDir string) []subagent {
	metas, _ := filepath.Glob(filepath.Join(sessionDir, "subagents", "*", "meta.json"))
	var out []subagent
	for _, p := range metas {
		var m struct {
			Parent      string `json:"parent_session_id"`
			Child       string `json:"child_session_id"`
			StartedAt   string `json:"started_at"`
			CompletedAt string `json:"completed_at"`
		}
		if kit.ReadJSON(p, &m) != nil || m.Child == "" {
			continue
		}
		s := subagent{parent: m.Parent, child: m.Child}
		if m.Parent == "" {
			s.parent = filepath.Base(sessionDir)
		}
		s.started, _ = kit.ParseTime(m.StartedAt)
		s.completed, _ = kit.ParseTime(m.CompletedAt)
		out = append(out, s)
	}
	return out
}

// sessionEvents collects usage from every local Grok session.
func sessionEvents(env *core.Env) []core.UsageEvent {
	root := sessionsDir(env)
	projects, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	bySession := map[string][]core.UsageEvent{}
	var subs []subagent
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		cwd, err := url.PathUnescape(p.Name())
		if err != nil {
			cwd = p.Name()
		}
		project := core.ProjectName(cwd)
		sessions, _ := os.ReadDir(filepath.Join(root, p.Name()))
		for _, s := range sessions {
			if !s.IsDir() {
				continue
			}
			sid := s.Name()
			dir := filepath.Join(root, p.Name(), sid)
			subs = append(subs, readSubagents(dir)...)
			var evs []core.UsageEvent
			if up := filepath.Join(dir, "updates.jsonl"); kit.Exists(up) {
				evs, err = kit.CachedEvents(env, up, func() ([]core.UsageEvent, error) { return parseUpdates(up, sid, project) })
				if err != nil {
					kit.Logf(env, "session %s/%s: %v", sid, filepath.Base(up), err) // never the full path (SPEC)
				}
			}
			if len(evs) == 0 {
				if uj := filepath.Join(dir, "usage.json"); kit.Exists(uj) {
					evs, _ = kit.CachedEvents(env, uj, func() ([]core.UsageEvent, error) { return parseUsageJSON(uj, sid, project) })
				}
			}
			if len(evs) > 0 {
				bySession[sid] = append(bySession[sid], evs...)
			}
		}
	}

	// Skip subagent sessions whose usage is already inside the parent turn that launched them.
	// Decide against the full set first, so nested subagents are judged by their own parent.
	skip := map[string]bool{}
	for _, s := range subs {
		if s.started.IsZero() || s.completed.IsZero() {
			continue
		}
		var ends []time.Time
		for _, e := range bySession[s.parent] {
			ends = append(ends, e.Time)
		}
		sort.Slice(ends, func(i, j int) bool { return ends[i].Before(ends[j]) })
		for _, end := range ends {
			if !end.Before(s.started) {
				if !s.completed.After(end.Add(time.Second)) {
					skip[s.child] = true
				}
				break
			}
		}
	}
	for sid := range skip {
		delete(bySession, sid)
	}

	var out []core.UsageEvent
	for _, evs := range bySession {
		out = append(out, kit.FilterSince(env, evs)...)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].DedupeKey < out[j].DedupeKey
	})
	return out
}
