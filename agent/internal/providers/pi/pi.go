// Package pi implements the "pi" provider: token usage from Pi (pi.dev coding agent) and OMP
// session transcripts (JSONL) — ~/.pi/agent/sessions, ~/.omp/agent/sessions, OMP profiles,
// $PI_CODING_AGENT_DIR / $PI_CODING_AGENT_SESSION_DIR. Mirrors CodexBar PiSessionCostScanner.
package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "pi"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Pi",
		Kinds:       []core.Kind{core.KindLocalLogs},
		DefaultOn:   true,
		Description: "Pi / OMP coding-agent token usage from local session transcripts",
		Docs:        "Reads ~/.pi/agent/sessions/**/*.jsonl and OMP session stores (~/.omp, profiles, PI_CODING_AGENT_DIR)",
	}
}

// sessionRoots returns candidate session directories (existing ones only, deduped).
func sessionRoots(env *core.Env) []string {
	home := env.Home
	var c []string
	if v := strings.TrimSpace(env.Options["session_dirs"]); v != "" {
		for _, p := range strings.Split(v, ",") {
			c = append(c, kit.ExpandHome(home, p))
		}
	}
	if v := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_SESSION_DIR")); v != "" {
		c = append(c, kit.ExpandHome(home, v))
	}
	if v := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); v != "" {
		c = append(c, filepath.Join(kit.ExpandHome(home, v), "sessions"))
	}
	c = append(c, filepath.Join(home, ".pi", "agent", "sessions"))
	ompName := ".omp"
	if v := strings.TrimSpace(os.Getenv("PI_CONFIG_DIR")); v != "" && !filepath.IsAbs(v) {
		ompName = v
	}
	omp := filepath.Join(home, ompName)
	c = append(c, filepath.Join(omp, "agent", "sessions"), filepath.Join(kit.DataHome(home), "omp", "sessions"))
	for _, profiles := range []string{filepath.Join(omp, "profiles"), filepath.Join(kit.DataHome(home), "omp", "profiles")} {
		if ents, err := os.ReadDir(profiles); err == nil {
			for _, e := range ents {
				if e.IsDir() {
					c = append(c, filepath.Join(profiles, e.Name(), "sessions"), filepath.Join(profiles, e.Name(), "agent", "sessions"))
				}
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range c {
		p = filepath.Clean(p)
		if seen[p] || !kit.IsDir(p) {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (provider) Detect(env *core.Env) bool { return len(sessionRoots(env)) > 0 }

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	var files []string
	for _, root := range sessionRoots(env) {
		files = append(files, kit.WalkFiles(root, func(n string) bool { return strings.HasSuffix(n, ".jsonl") })...)
	}
	sort.Strings(files)
	res := &core.Result{}
	seen := map[string]bool{}
	for _, f := range files {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if st, err := os.Stat(f); err == nil && !env.Since.IsZero() && st.ModTime().Before(env.Since) {
			continue
		}
		evs, err := kit.CachedEvents(env, f, func() ([]core.UsageEvent, error) { return parseFile(f) })
		if err != nil {
			kit.Logf(env, "pi: skip unreadable session file")
			continue
		}
		for _, e := range kit.FilterSince(env, evs) {
			if e.DedupeKey != "" {
				if seen[e.DedupeKey] {
					continue
				}
				seen[e.DedupeKey] = true
			}
			res.Events = append(res.Events, e)
		}
	}
	return res, nil
}

func parseFile(path string) ([]core.UsageEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parse(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

type modelCtx struct{ provider, model string }

func parse(r interface{ Read([]byte) (int, error) }, fallbackSession string) ([]core.UsageEvent, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	sessionID, cwd := "", ""
	var cur modelCtx
	var out []core.UsageEvent
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var o map[string]any
		if json.Unmarshal(line, &o) != nil {
			continue
		}
		switch kit.Str(o["type"]) {
		case "session":
			if sessionID == "" {
				sessionID = kit.FirstStr(o, "id", "sessionId", "session_id")
			}
			if cwd == "" {
				cwd = kit.Str(o["cwd"])
			}
		case "model_change":
			cur = modelCtx{provider: kit.Str(o["provider"]), model: kit.Str(o["modelId"])}
		case "message":
			msg := kit.Map(o["message"])
			if msg == nil || kit.Str(msg["role"]) != "assistant" {
				continue
			}
			ev, ok := assistantEvent(o, msg, cur)
			if !ok {
				continue
			}
			ev.Project = core.ProjectName(cwd)
			sid := sessionID
			if sid == "" {
				sid = fallbackSession
			}
			if eid := kit.Str(o["id"]); eid != "" {
				ev.DedupeKey = "pi:" + sid + ":" + eid
			}
			out = append(out, ev)
		}
	}
	return out, sc.Err()
}

func assistantEvent(entry, msg map[string]any, cur modelCtx) (core.UsageEvent, bool) {
	usage := kit.Map(msg["usage"])
	if usage == nil {
		return core.UsageEvent{}, false
	}
	input, _ := kit.FirstInt(usage, "input", "inputTokens", "input_tokens", "promptTokens", "prompt_tokens")
	cacheRead, _ := kit.FirstInt(usage, "cacheRead", "cacheReadTokens", "cache_read", "cache_read_tokens", "cacheReadInputTokens", "cache_read_input_tokens")
	cacheWrite, _ := kit.FirstInt(usage, "cacheWrite", "cacheWriteTokens", "cache_write", "cache_write_tokens", "cacheCreationTokens", "cache_creation_tokens", "cacheCreationInputTokens", "cache_creation_input_tokens")
	output, _ := kit.FirstInt(usage, "output", "outputTokens", "output_tokens", "completionTokens", "completion_tokens")
	reasoning, _ := kit.FirstInt(usage, "reasoning", "reasoningTokens", "reasoning_tokens")
	total, hasTotal := kit.FirstInt(usage, "totalTokens", "total_tokens", "tokenCount", "token_count")

	t := core.Tokens{Input: input, CacheRead: cacheRead, CacheWrite: cacheWrite, Output: output}
	if reasoning > 0 {
		base := input + cacheRead + cacheWrite + output
		if hasTotal && total == base+reasoning {
			t.Reasoning = reasoning // reported separately
		} else {
			t.Output, t.Reasoning = kit.SplitReasoning(output, reasoning) // included in output
		}
	}
	if t.Total() == 0 {
		return core.UsageEvent{}, false
	}
	model := kit.FirstStr(msg, "model", "modelId")
	if model == "" {
		model = kit.FirstStr(entry, "model", "modelId")
	}
	if model == "" {
		model = cur.model
	}
	if model == "" {
		model = "unknown"
	}
	ts, ok := kit.ParseTime(msg["timestamp"])
	if !ok {
		ts, ok = kit.ParseTime(entry["timestamp"])
	}
	if !ok {
		return core.UsageEvent{}, false
	}
	recorded, _ := kit.Float(kit.Get(usage, "cost", "total"))
	backend := kit.Str(msg["provider"])
	if backend == "" {
		backend = cur.provider
	}
	return core.UsageEvent{
		Provider: id,
		Model:    model,
		Time:     ts.Truncate(time.Millisecond),
		Source:   core.SourceLocalLog,
		Tokens:   t,
		Requests: 1,
		CostUSD:  kit.CostOf(kit.PricingProvider(backend, id), model, ts, t, recorded),
	}, true
}
