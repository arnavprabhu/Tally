// Package gemini implements the "gemini" provider:
//
//   - Local logs: Gemini CLI chat recordings ~/.gemini/tmp/<project>/chats/session-*.json(l)
//     (per-message token counts written by the CLI's ChatRecordingService).
//   - Limits: Gemini CLI OAuth (~/.gemini/oauth_creds.json) → Cloud Code
//     loadCodeAssist (tier/project) + retrieveUserQuota (per-model daily quota), same calls as
//     CodexBar. Read-only: an expired access token is NOT refreshed (run `gemini` to refresh).
package gemini

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "gemini"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Gemini CLI",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth},
		DefaultOn:   true,
		Description: "Gemini CLI token usage from chat recordings + daily model quotas",
		Docs:        "Reads ~/.gemini/tmp/*/chats/session-*.json; quota via the Gemini CLI Google login (~/.gemini/oauth_creds.json, never refreshed)",
	}
}

func geminiDir(env *core.Env) string {
	if v := strings.TrimSpace(env.Options["gemini_dir"]); v != "" {
		return kit.ExpandHome(env.Home, v)
	}
	if v := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); v != "" {
		return filepath.Join(kit.ExpandHome(env.Home, v), ".gemini")
	}
	return filepath.Join(env.Home, ".gemini")
}

func (provider) Detect(env *core.Env) bool {
	d := geminiDir(env)
	return kit.AnyExists(filepath.Join(d, "tmp"), filepath.Join(d, "oauth_creds.json"))
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	d := geminiDir(env)
	res.Events = collectLogs(ctx, env, filepath.Join(d, "tmp"))
	acct, limits, err := fetchQuota(ctx, env, d, endpoints{codeAssist: codeAssistURL, quota: quotaURL})
	// Local-log events stay on the unknown account (""): the recordings don't say which
	// login produced them, and re-attributing history on login changes would double count.
	if acct != nil {
		res.Accounts = append(res.Accounts, *acct)
	}
	res.Limits = limits
	return res, err
}

/* ───────── chat recordings ───────── */

var hashDirRe = regexp.MustCompile(`^[0-9a-f]{32,64}$`)

func collectLogs(ctx context.Context, env *core.Env, tmp string) []core.UsageEvent {
	ents, err := os.ReadDir(tmp)
	if err != nil {
		return nil
	}
	var out []core.UsageEvent
	seen := map[string]bool{}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		projDir := filepath.Join(tmp, e.Name())
		chats := filepath.Join(projDir, "chats")
		files := kit.WalkFiles(chats, func(n string) bool {
			return strings.HasPrefix(n, "session-") && (strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".jsonl"))
		})
		if len(files) == 0 {
			continue
		}
		project := projectName(projDir, e.Name())
		sort.Strings(files)
		for _, f := range files {
			if ctx.Err() != nil {
				return out
			}
			if st, err := os.Stat(f); err == nil && !env.Since.IsZero() && st.ModTime().Before(env.Since) {
				continue
			}
			evs, err := kit.CachedEvents(env, f, func() ([]core.UsageEvent, error) {
				data, err := os.ReadFile(f)
				if err != nil {
					return nil, err
				}
				return parseChat(data, project), nil
			})
			if err != nil {
				continue
			}
			for _, ev := range kit.FilterSince(env, evs) {
				if ev.DedupeKey != "" {
					if seen[ev.DedupeKey] {
						continue
					}
					seen[ev.DedupeKey] = true
				}
				out = append(out, ev)
			}
		}
	}
	return out
}

// projectName: basename from tmp/<dir>/.project_root when present; otherwise the dir name
// unless it's an opaque hash.
func projectName(projDir, dirName string) string {
	if b, err := os.ReadFile(filepath.Join(projDir, ".project_root")); err == nil {
		if p := core.ProjectName(strings.TrimSpace(string(b))); p != "" {
			return p
		}
	}
	if hashDirRe.MatchString(dirName) {
		return ""
	}
	return dirName
}

// parseChat handles both the JSON ConversationRecord ({sessionId, messages:[…]}) and a
// JSONL variant (one record per line, optional header line with sessionId).
func parseChat(data []byte, project string) []core.UsageEvent {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil
	}
	var records []map[string]any
	sessionID := ""
	var conv map[string]any
	if data[0] == '{' && json.Unmarshal(data, &conv) == nil && conv["messages"] != nil {
		sessionID = kit.Str(conv["sessionId"])
		if msgs, ok := conv["messages"].([]any); ok {
			for _, m := range msgs {
				if mm := kit.Map(m); mm != nil {
					records = append(records, mm)
				}
			}
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var o map[string]any
			if json.Unmarshal(sc.Bytes(), &o) != nil {
				continue
			}
			if sessionID == "" {
				sessionID = kit.Str(o["sessionId"])
			}
			if inner := kit.Map(o["message"]); inner != nil && o["tokens"] == nil {
				o = inner
			}
			records = append(records, o)
		}
	}
	var out []core.UsageEvent
	for _, m := range records {
		tok := kit.Map(m["tokens"])
		if tok == nil {
			continue
		}
		typ := kit.Str(m["type"])
		if typ != "" && typ != "gemini" && typ != "model" && typ != "assistant" {
			continue
		}
		ts, ok := kit.ParseTime(m["timestamp"])
		if !ok {
			continue
		}
		input, _ := kit.FirstInt(tok, "input", "prompt", "promptTokenCount")
		output, _ := kit.FirstInt(tok, "output", "candidates", "candidatesTokenCount")
		cached, _ := kit.FirstInt(tok, "cached", "cachedContentTokenCount")
		thoughts, _ := kit.FirstInt(tok, "thoughts", "thoughtsTokenCount")
		tool, _ := kit.FirstInt(tok, "tool", "toolUsePromptTokenCount")
		// promptTokenCount includes cached content.
		if cached > input {
			cached = input
		}
		t := core.Tokens{Input: input - cached + tool, CacheRead: cached, Output: output, Reasoning: thoughts}
		if t.Total() == 0 {
			continue
		}
		model := kit.Str(m["model"])
		if model == "" {
			model = "gemini"
		}
		ev := core.UsageEvent{
			Provider: id, Model: model, Project: project, Time: ts, Source: core.SourceLocalLog,
			Tokens: t, Requests: 1, CostUSD: kit.CostOf(id, model, ts, t, 0),
		}
		if mid := kit.Str(m["id"]); mid != "" {
			ev.DedupeKey = "gemini:" + sessionID + ":" + mid
		}
		out = append(out, ev)
	}
	return out
}
