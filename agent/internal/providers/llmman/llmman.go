// Package llmman ports CodexBar's llmman plugin: a local model daemon
// (`llmman serve`, default http://127.0.0.1:17434). GET /llmman/node reports
// memory and loaded/stored models; Tally reports loaded-model memory use.
package llmman

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "http://127.0.0.1:17434"

// Provider is the registered llmman provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "llmman", Name: "llmman", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"LLMMAN_API_KEY"}, DefaultOn: true,
		Description: "llmman local daemon: loaded model memory",
		Docs:        "Local llmman daemon; enable with options.base_url / LLMMAN_HOST (default http://127.0.0.1:17434) and optional key (`tally keys set llmman` or LLMMAN_API_KEY)",
	},
	// No network probing in Detect: require an explicit host or key.
	DetectFn: func(env *core.Env) bool {
		return gatewaykit.Key(env) != "" || gatewaykit.Setting(env, "base_url", "LLMMAN_HOST") != ""
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func baseURL(env *core.Env) string {
	b := gatewaykit.SelfHostedURL(env, defaultBase, "LLMMAN_HOST")
	if !strings.Contains(b, "://") {
		b = "http://" + b
		if !strings.Contains(strings.TrimPrefix(b, "http://"), ":") {
			b += ":17434"
		}
	}
	return strings.TrimSuffix(b, "/v1")
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	base := baseURL(env)
	host, _ := os.Hostname()
	r.SetAccount("llmman:"+host+":"+base, "llmman @ "+strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://"), "", core.BillingFree)
	headers := map[string]string{}
	if k := gatewaykit.Key(env); k != "" {
		headers = gatewaykit.Bearer(k)
	}
	c := gatewaykit.NewClient(env, "llmman", headers)
	var node struct {
		Memory *gatewaykit.Num            `json:"memory"`
		Loaded map[string]*gatewaykit.Num `json:"loaded"`
		Stored map[string]*gatewaykit.Num `json:"stored"`
	}
	if err := c.GetJSON(ctx, base+"/llmman/node", nil, &node); err != nil {
		return fmt.Errorf("%w (is `llmman serve` running?)", err)
	}
	if node.Memory == nil || node.Loaded == nil {
		return fmt.Errorf("llmman: unrecognized /llmman/node response")
	}
	var inUse float64
	for _, v := range node.Loaded {
		inUse += v.F()
	}
	if mem := node.Memory.F(); mem > 0 {
		r.Window("memory", fmt.Sprintf("Loaded models (%d)", len(node.Loaded)), inUse, mem, "bytes", nil)
	}
	return nil
}
