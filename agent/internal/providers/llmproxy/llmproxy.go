// Package llmproxy ports CodexBar's LLM Proxy plugin (LLM-API-Key-Proxy):
// GET {base}/v1/quota-stats.
package llmproxy

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

// Provider is the registered LLM Proxy provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "llmproxy", Name: "LLM Proxy", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"LLM_PROXY_API_KEY"}, DefaultOn: true,
		Description: "LLM-API-Key-Proxy quota groups, request/token counters and approx. cost",
		Docs:        "Self-hosted proxy: key (`tally keys set llmproxy` or LLM_PROXY_API_KEY) + base URL (options.base_url or LLM_PROXY_BASE_URL)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type stats struct {
	CredentialCount *gatewaykit.Num `json:"credential_count"`
	ActiveCount     *gatewaykit.Num `json:"active_count"`
	TotalRequests   *gatewaykit.Num `json:"total_requests"`
	ApproxCost      *gatewaykit.Num `json:"approx_cost"`
	Tokens          struct {
		InputCached   *gatewaykit.Num `json:"input_cached"`
		InputUncached *gatewaykit.Num `json:"input_uncached"`
		Output        *gatewaykit.Num `json:"output"`
	} `json:"tokens"`
	QuotaGroups any `json:"quota_groups"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "llmproxy")
	if err != nil {
		return err
	}
	base := gatewaykit.SelfHostedURL(env, "", "LLM_PROXY_BASE_URL")
	r.SetAccount("llmproxy:"+base+":"+core.AccountKey(key), "LLM Proxy "+gatewaykit.MaskKey(key), "", core.BillingAPI)
	if base == "" {
		return fmt.Errorf("llmproxy: set the proxy base URL (options.base_url or LLM_PROXY_BASE_URL)")
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	c := gatewaykit.NewClient(env, "LLM Proxy", gatewaykit.Bearer(key))
	var root struct {
		Summary *struct {
			TotalRequests *gatewaykit.Num `json:"total_requests"`
			TotalTokens   *gatewaykit.Num `json:"total_tokens"`
			ApproxCost    *gatewaykit.Num `json:"approx_cost"`
		} `json:"summary"`
		Providers map[string]stats `json:"providers"`
	}
	if err := c.GetJSON(ctx, base+"/quota-stats", nil, &root); err != nil {
		return err
	}
	if root.Providers == nil {
		return fmt.Errorf("LLM Proxy: unrecognized quota-stats response")
	}
	minRemaining := -1.0
	var reset *time.Time
	now := r.Now()
	var requests, tokens, cost float64
	for _, s := range root.Providers {
		requests += s.TotalRequests.F()
		tokens += s.Tokens.InputCached.F() + s.Tokens.InputUncached.F() + s.Tokens.Output.F()
		cost += s.ApproxCost.F()
		var groups []any
		switch g := s.QuotaGroups.(type) {
		case []any:
			groups = g
		case map[string]any:
			for _, v := range g {
				groups = append(groups, v)
			}
		}
		for _, raw := range groups {
			g, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if rem, ok := g["remaining_percent"].(float64); ok && (minRemaining < 0 || rem < minRemaining) {
				minRemaining = rem
			}
			if rs, ok := g["reset_time"].(string); ok {
				if t, ok := gatewaykit.ParseTime(rs); ok && t.After(now) && (reset == nil || t.Before(*reset)) {
					reset = &t
				}
			}
		}
	}
	if minRemaining >= 0 {
		used := 100 - minRemaining
		if used < 0 {
			used = 0
		}
		if used > 100 {
			used = 100
		}
		r.Percent("quota", "Most-used quota group", used, reset)
	}
	if root.Summary != nil {
		if root.Summary.TotalRequests != nil {
			requests = root.Summary.TotalRequests.F()
		}
		if root.Summary.TotalTokens != nil {
			tokens = root.Summary.TotalTokens.F()
		}
		if root.Summary.ApproxCost != nil {
			cost = root.Summary.ApproxCost.F()
		}
	}
	// quota-stats counters are cumulative since proxy start (no time range), so they
	// are reported as counters, not hour buckets.
	r.AddLimit(core.Limit{Window: "requests_total", Label: "Requests (since proxy start)", Used: core.F64(requests), Unit: "requests"})
	r.AddLimit(core.Limit{Window: "tokens_total", Label: "Tokens (since proxy start)", Used: core.F64(tokens), Unit: "tokens"})
	if cost > 0 {
		r.AddLimit(core.Limit{Window: "approx_spend", Label: "Approx. spend (since proxy start)", Used: core.F64(cost), Unit: "usd", ResetsAt: reset})
	}
	return nil
}
