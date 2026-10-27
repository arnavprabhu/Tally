// Package aiand ports CodexBar's ai& plugin: GET api.aiand.com/logs?range=30days
// (per-request cost/tokens, booked into hour buckets per model).
package aiand

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.aiand.com"

// Provider is the registered ai& provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "aiand", Name: "ai&", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"AIAND_API_KEY"}, DefaultOn: true,
		Description: "ai& per-request spend and tokens (last 30 days)",
		Docs:        "ai& logs API (`tally keys set aiand` or AIAND_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type logRow struct {
	ID           string          `json:"id"`
	Model        string          `json:"model"`
	InputTokens  *gatewaykit.Num `json:"input_tokens"`
	OutputTokens *gatewaykit.Num `json:"output_tokens"`
	CachedTokens *gatewaykit.Num `json:"cached_tokens"`
	Cost         *gatewaykit.Num `json:"cost"`
	Currency     string          `json:"currency"`
	CreatedAt    string          `json:"created_at"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "aiand")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "ai&", gatewaykit.Bearer(key))
	after, afterID := "", ""
	nonUSD := false
	for page := 0; page < 10; page++ {
		u := base + "/logs?range=30days&limit=100"
		if after != "" && afterID != "" {
			u += "&after=" + url.QueryEscape(after) + "&after_id=" + url.QueryEscape(afterID)
		}
		resp, err := c.Get(ctx, u, nil)
		if err != nil {
			return err
		}
		if resp.Status == 402 {
			return fmt.Errorf("ai&: organization is out of credits (HTTP 402)")
		}
		var d struct {
			Data        []logRow `json:"data"`
			HasMore     bool     `json:"has_more"`
			NextAfter   string   `json:"next_after"`
			NextAfterID string   `json:"next_after_id"`
		}
		if err := c.Decode(resp, &d); err != nil {
			return err
		}
		for _, row := range d.Data {
			t, ok := gatewaykit.ParseTime(row.CreatedAt)
			if !ok {
				continue
			}
			cached := row.CachedTokens.I()
			in := row.InputTokens.I() - cached
			if in < 0 {
				in = 0
			}
			cost := 0.0
			if strings.EqualFold(strings.TrimSpace(row.Currency), "usd") {
				cost = row.Cost.F()
			} else if row.Cost != nil {
				nonUSD = true
			}
			r.Event(gatewaykit.FirstNonEmpty(row.Model, "unknown"), t,
				core.Tokens{Input: in, Output: row.OutputTokens.I(), CacheRead: cached}, 1, cost, core.SourceBillingAPI)
		}
		after, afterID = d.NextAfter, d.NextAfterID
		if !d.HasMore || after == "" || afterID == "" {
			break
		}
	}
	if nonUSD && env != nil && env.Logf != nil {
		env.Logf("aiand: non-USD costs are not converted; only tokens/requests recorded for them")
	}
	return nil
}
