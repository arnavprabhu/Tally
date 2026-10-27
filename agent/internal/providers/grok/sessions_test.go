package grok

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
	"github.com/arnavprabhu/tally/agent/internal/runtime"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// turnLine is one ACP turn_completed update as Grok writes it to updates.jsonl.
func turnLine(sid, prompt string, at time.Time, model string, in, cached, out, reasoning, calls int64, ticks float64) string {
	return fmt.Sprintf(`{"timestamp":%d,"method":"_x.ai/session/update","params":{"sessionId":%q,"update":{"sessionUpdate":"turn_completed","prompt_id":%q,"stop_reason":"end_turn","usage":{"inputTokens":%d,"outputTokens":%d,"totalTokens":%d,"cachedReadTokens":%d,"cacheCreationTokens":0,"reasoningTokens":%d,"modelCalls":%d,"costUsdTicks":%.0f,"modelUsage":{%q:{"inputTokens":%d,"outputTokens":%d,"totalTokens":%d,"cachedReadTokens":%d,"cacheCreationTokens":0,"reasoningTokens":%d,"modelCalls":%d,"costUsdTicks":%.0f}}}},"_meta":{}}}`,
		at.Unix(), sid, prompt, in, out, in+out, cached, reasoning, calls, ticks, model, in, out, in+out, cached, reasoning, calls, ticks)
}

// The Grok CLI's own session store is the only place Grok Build token usage exists;
// before, the provider reported credits only and usage never showed up.
func TestSessionUsage(t *testing.T) {
	now := time.Date(2026, 10, 26, 20, 0, 0, 0, time.UTC)
	home := t.TempDir()
	root := filepath.Join(home, ".grok", "sessions")
	proj := filepath.Join(root, "%2FUsers%2Fme%2Fcode%2FTally")
	t1 := time.Date(2026, 10, 26, 15, 10, 0, 0, time.UTC)
	t2 := time.Date(2026, 10, 26, 16, 5, 0, 0, time.UTC)

	// Parent session: two turns. Turn 2 launches two subagents.
	writeFile(t, filepath.Join(proj, "parent", "updates.jsonl"), strings.Join([]string{
		`{"timestamp":1,"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"text":"turn_completed is mentioned in chat"}}}}`,
		turnLine("parent", "p1", t1, "grok-4.7-build", 1000, 600, 100, 40, 2, 5e8), // $0.05
		turnLine("parent", "p2", t2, "grok-4.7-build", 5000, 4000, 300, 0, 9, 2e9), // $0.20, includes child-in
	}, "\n")+"\n")
	// child-in finished before turn p2 ended → already inside p2 → skipped.
	writeFile(t, filepath.Join(proj, "parent", "subagents", "a", "meta.json"),
		`{"parent_session_id":"parent","child_session_id":"child-in","started_at":"2026-10-26T15:30:00Z","completed_at":"2026-10-26T16:00:00Z"}`)
	writeFile(t, filepath.Join(proj, "child-in", "updates.jsonl"),
		turnLine("child-in", "c1", t2.Add(-5*time.Minute), "grok-4.7-build", 800, 0, 50, 0, 3, 1e9)+"\n")
	// child-bg outlived turn p2 (background) → in no parent turn → counted.
	writeFile(t, filepath.Join(proj, "parent", "subagents", "b", "meta.json"),
		`{"parent_session_id":"parent","child_session_id":"child-bg","started_at":"2026-10-26T15:40:00Z","completed_at":"2026-10-26T17:00:00Z"}`)
	writeFile(t, filepath.Join(proj, "child-bg", "updates.jsonl"),
		turnLine("child-bg", "b1", time.Date(2026, 10, 26, 17, 0, 0, 0, time.UTC), "grok-4.7", 200, 0, 20, 0, 1, 3e8)+"\n")
	// Session with only usage.json (no turns in its update stream).
	writeFile(t, filepath.Join(root, "%2Ftmp%2Fother", "legacy", "updates.jsonl"), `{"timestamp":1,"method":"x","params":{}}`+"\n")
	writeFile(t, filepath.Join(root, "%2Ftmp%2Fother", "legacy", "usage.json"),
		`{"sessionId":"legacy","turns":[{"turnNumber":1,"endedAt":"2026-10-25T09:30:00+00:00","inputTokens":0,"outputTokens":0,"totalTokens":0,"modelCalls":0},
		 {"turnNumber":2,"endedAt":"2026-10-25T10:30:00+00:00","inputTokens":300,"outputTokens":30,"cachedReadTokens":100,"cacheCreationTokens":0,"reasoningTokens":10,"totalTokens":330,"modelCalls":1,"costUsdTicks":100000000,"primaryModelId":"grok-4.6-build",
		  "modelUsage":{"grok-4.6-build":{"inputTokens":300,"outputTokens":30,"cachedReadTokens":100,"cacheCreationTokens":0,"reasoningTokens":10,"totalTokens":330,"modelCalls":1,"costUsdTicks":100000000}}}]}`)
	// Empty session (MCP init only).
	writeFile(t, filepath.Join(proj, "empty", "updates.jsonl"), `{"timestamp":1,"method":"x","params":{}}`+"\n")
	// Cached login: billing API down, usage must still land on this account.
	writeFile(t, filepath.Join(home, ".grok", "auth.json"),
		`{"https://auth.x.ai::client":{"key":"bearer-tok-abcdef","email":"me@example.com","expires_at":"2026-12-01T00:00:00Z"}}`)

	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/billing": apitest.Status(503, `{}`)})
	env := s.Env("", nil)
	env.Home, env.Now, env.Since = home, now, now.AddDate(0, 0, -90)
	if !p().Detect(env) {
		t.Fatal("detect")
	}
	res, err := p().Collect(t.Context(), env)
	if err == nil {
		t.Fatal("billing failure should still be reported")
	}
	if res.Replace {
		t.Fatal("local session turns must merge as increments, not replace")
	}
	if len(res.Accounts) != 1 || res.Accounts[0].Label != "me@example.com" || res.Accounts[0].BillingMode != core.BillingSubscription {
		t.Fatalf("accounts = %+v", res.Accounts)
	}
	byKey := map[string]core.UsageEvent{}
	for _, e := range res.Events {
		if e.AccountKey != core.AccountKey("me@example.com") {
			t.Fatalf("event on wrong account: %+v", e)
		}
		byKey[e.DedupeKey] = e
	}
	if len(byKey) != 4 {
		t.Fatalf("want 4 turn events (p1, p2, child-bg, legacy t2), got %d: %v", len(byKey), byKey)
	}
	if _, ok := byKey["grok:child-in:c1:grok-4.7-build"]; ok {
		t.Fatal("subagent already included in the parent turn was double counted")
	}
	e := byKey["grok:parent:p1:grok-4.7-build"]
	// inputTokens is the full prompt: uncached = 1000 - 600; output 100 includes 40 reasoning.
	if e.Tokens.Input != 400 || e.Tokens.CacheRead != 600 || e.Tokens.Output != 60 || e.Tokens.Reasoning != 40 ||
		e.Requests != 2 || !apitest.Near(e.CostUSD, 0.05) || !e.Time.Equal(t1) || e.Project != "Tally" || e.Source != core.SourceLocalLog {
		t.Fatalf("p1 = %+v", e)
	}
	if bg := byKey["grok:child-bg:b1:grok-4.7"]; bg.Model != "grok-4.7" || !apitest.Near(bg.CostUSD, 0.03) {
		t.Fatalf("background subagent = %+v", bg)
	}
	if lg := byKey["grok:legacy:t2:grok-4.6-build"]; lg.Tokens.Input != 200 || lg.Project != "other" || !apitest.Near(lg.CostUSD, 0.01) {
		t.Fatalf("usage.json turn = %+v", lg)
	}

	// Through the runtime: everything survives normalization, totals are stable on re-sync.
	var kept int
	for _, ev := range res.Events {
		if runtime.NormalizeEvent(&ev, id, env.Since, now.Add(time.Hour), res.Replace) {
			kept++
		}
	}
	if kept != 4 {
		t.Fatalf("runtime kept %d of 4 events", kept)
	}
}
