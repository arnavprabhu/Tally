// Package wayfinder ports CodexBar's Wayfinder provider: a local routing gateway
// (`wayfinder-router serve`, default http://127.0.0.1:8088). It reads /healthz,
// /router/models and /v1/savings?period=30d. The gateway has no quota or billing
// semantics, so Tally reports the 30-day routed requests/tokens/realized cost and
// savings as counter "limits" (not hour buckets — the API only returns a rolling total).
package wayfinder

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "http://127.0.0.1:8088"

// Provider is the registered Wayfinder provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "wayfinder", Name: "Wayfinder", Kinds: gatewaykit.APIKeyKinds, EnvKeys: nil, DefaultOn: true,
		Description: "Wayfinder local router: 30-day routed requests, tokens, cost and savings",
		Docs:        "Local gateway; enable with options.base_url or WAYFINDER_GATEWAY_URL (default http://127.0.0.1:8088); no key",
	},
	DetectFn: func(env *core.Env) bool {
		return gatewaykit.Setting(env, "base_url", "WAYFINDER_GATEWAY_URL") != ""
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	base := gatewaykit.SelfHostedURL(env, defaultBase, "WAYFINDER_GATEWAY_URL")
	host, _ := os.Hostname()
	c := gatewaykit.NewClient(env, "Wayfinder", nil)
	var health struct {
		Status      string   `json:"status"`
		Offline     bool     `json:"offline"`
		MissingKeys []string `json:"missing_keys"`
	}
	var models struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
		DryRun bool `json:"dry_run"`
	}
	var sav struct {
		Priced   bool            `json:"priced"`
		Requests *gatewaykit.Num `json:"requests"`
		Tokens   *gatewaykit.Num `json:"tokens"`
		Realized *gatewaykit.Num `json:"realized"`
		Baseline *gatewaykit.Num `json:"baseline"`
		Saved    *gatewaykit.Num `json:"saved"`
		SavedPct *gatewaykit.Num `json:"saved_pct"`
	}
	label := "Wayfinder @ " + strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")
	r.SetAccount("wayfinder:"+host+":"+base, label, "", core.BillingFree)
	if err := c.GetJSON(ctx, base+"/healthz", nil, &health); err != nil {
		return fmt.Errorf("%w (is `wayfinder-router serve` running?)", err)
	}
	if err := c.GetJSON(ctx, base+"/router/models", nil, &models); err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/v1/savings?period=30d", nil, &sav); err != nil {
		return err
	}
	status := "Local gateway"
	switch {
	case health.Offline:
		status = "Offline mode"
	case models.DryRun:
		status = "Dry run"
	case health.Status == "degraded":
		status = fmt.Sprintf("Degraded (%d keys missing)", len(health.MissingKeys))
	}
	r.Account.PlanName = fmt.Sprintf("%s · %d models", status, len(models.Models))
	r.AddLimit(core.Limit{Window: "requests_30d", Label: "Routed requests (30d)", Used: core.F64(sav.Requests.F()), Unit: "requests"})
	r.AddLimit(core.Limit{Window: "tokens_30d", Label: "Routed tokens (30d)", Used: core.F64(sav.Tokens.F()), Unit: "tokens"})
	if sav.Priced {
		r.AddLimit(core.Limit{Window: "spend_30d", Label: "Realized cost (30d)", Used: core.F64(sav.Realized.F()),
			Limit: core.F64(sav.Baseline.F()), Unit: "usd"})
		if sav.Saved.F() > 0 {
			r.AddLimit(core.Limit{Window: "saved_30d", Label: "Saved vs highest-cost route (30d)", Used: core.F64(sav.Saved.F()), Unit: "usd"})
		}
	}
	return nil
}
