// Package parallel ports CodexBar's Parallel plugin (browser-session only):
// POST platform.parallel.ai/api/rpc/billing/payments/refresh-balance.
package parallel

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://platform.parallel.ai"

// Provider is the registered Parallel provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "parallel", Name: "Parallel", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "Parallel web-search API account balance",
		Docs:        gatewaykit.CookieDocs("parallel", "platform.parallel.ai"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "parallel", "platform.parallel.ai")
	if err != nil {
		return err
	}
	r.SetAccount("parallel:browser-session", "Parallel (browser session)", "", core.BillingAPI)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Parallel", map[string]string{"Cookie": cookie, "Origin": defaultBase})
	resp, err := c.Do(ctx, "POST", base+"/api/rpc/billing/payments/refresh-balance", map[string]any{}, nil)
	if err != nil {
		return err
	}
	if resp.Status >= 300 && resp.Status < 400 || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return fmt.Errorf("Parallel: session expired — paste a fresh Cookie header")
	}
	var d struct {
		Kind string `json:"kind"`
		Data *struct {
			Balance                  *gatewaykit.Num `json:"balance"`
			PendingDebitBalanceCents *gatewaykit.Num `json:"pendingDebitBalanceCents"`
		} `json:"data"`
	}
	if err := c.Decode(resp, &d); err != nil {
		return err
	}
	if d.Kind != "ok" || d.Data == nil || d.Data.Balance == nil {
		return fmt.Errorf("Parallel: billing response format changed")
	}
	r.Balance("credits", "Balance", d.Data.Balance.F()/100, "usd")
	return nil
}
