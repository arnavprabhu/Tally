//go:build idelive

// Live smoke test against this machine's real IDE data (read-only). Prints only
// aggregates. Run: go test -tags idelive -run TestLive -v ./internal/providers/idekit/
package idekit_test

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/all"
)

var ideIDs = []string{"antigravity", "augment", "clinepass", "codebuff", "coderabbit", "commandcode", "cursor", "devin", "devpass", "gitkraken", "helmcode", "hyper", "ibmbob", "jetbrains", "manus", "muse", "museai", "notion", "raycast", "t3chat", "traecn", "v0", "warp", "windsurf", "workbuddy", "zed", "zoommate"}

func TestLive(t *testing.T) {
	home, _ := os.UserHomeDir()
	env := &core.Env{Home: home, OS: runtime.GOOS, HTTP: &http.Client{Timeout: 10 * time.Second},
		Now: time.Now(), Since: time.Now().Add(-90 * 24 * time.Hour), Options: map[string]string{},
		Logf: func(string, ...any) {}}
	for _, id := range ideIDs {
		p, ok := core.Get(id)
		if !ok {
			t.Errorf("%s not registered", id)
			continue
		}
		if !p.Detect(env) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		res, err := p.Collect(ctx, env)
		cancel()
		if err != nil {
			t.Logf("%-12s detected; collect error: %v", id, err)
			continue
		}
		plan := false
		for _, a := range res.Accounts {
			plan = plan || a.PlanName != ""
		}
		var tokens int64
		for _, e := range res.Events {
			tokens += e.Tokens.Total()
		}
		t.Logf("%-12s ok: accounts=%d planKnown=%v limits=%d events=%d tokens=%d", id, len(res.Accounts), plan, len(res.Limits), len(res.Events), tokens)
	}
}
