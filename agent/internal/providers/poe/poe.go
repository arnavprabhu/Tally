// Package poe ports CodexBar's Poe plugin: /usage/current_balance and
// /usage/points_history (per-request points/cost, booked into hour buckets).
package poe

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.poe.com"

// Provider is the registered Poe provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "poe", Name: "Poe", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"POE_API_KEY"}, DefaultOn: true,
		Description: "Poe point balance and per-bot usage history",
		Docs:        "Poe API key (`tally keys set poe` or POE_API_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type entry struct {
	QueryID      string          `json:"query_id"`
	CreationTime any             `json:"creation_time"`
	Timestamp    any             `json:"timestamp"`
	CreatedAt    any             `json:"created_at"`
	CostPoints   *gatewaykit.Num `json:"cost_points"`
	Points       *gatewaykit.Num `json:"points"`
	PointCost    *gatewaykit.Num `json:"point_cost"`
	CostUSD      *gatewaykit.Num `json:"cost_usd"`
	USD          *gatewaykit.Num `json:"usd"`
	BotName      string          `json:"bot_name"`
}

func (e entry) when() (t any) {
	for _, v := range []any{e.CreationTime, e.Timestamp, e.CreatedAt} {
		if v != nil {
			return v
		}
	}
	return nil
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "poe")
	if err != nil {
		return err
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Poe", gatewaykit.Bearer(key))
	var bal struct {
		CurrentPointBalance *gatewaykit.Num `json:"current_point_balance"`
	}
	if err := c.GetJSON(ctx, base+"/usage/current_balance", nil, &bal); err != nil {
		return err
	}
	if bal.CurrentPointBalance != nil {
		r.Balance("credits", "Point balance", bal.CurrentPointBalance.F(), "credits")
	}
	// History is best effort, like CodexBar (30 days, ≤5 pages of 100).
	cutoff := r.Now().AddDate(0, 0, -30)
	if env != nil && !env.Since.IsZero() && env.Since.After(cutoff) {
		cutoff = env.Since
	}
	cursor := ""
	for page := 0; page < 5; page++ {
		q := "?limit=100"
		if cursor != "" {
			q += "&starting_after=" + url.QueryEscape(cursor)
		}
		var root struct {
			Data       []entry `json:"data"`
			Items      []entry `json:"items"`
			Results    []entry `json:"results"`
			NextCursor string  `json:"next_cursor"`
			HasMore    bool    `json:"has_more"`
		}
		if err := c.GetJSON(ctx, base+"/usage/points_history"+q, nil, &root); err != nil {
			if env != nil && env.Logf != nil {
				env.Logf("poe: points history unavailable: %v", err)
			}
			break
		}
		rows := root.Data
		if rows == nil {
			rows = root.Items
		}
		if rows == nil {
			rows = root.Results
		}
		reachedCutoff := false
		for _, e := range rows {
			t, ok := parseWhen(e.when())
			if !ok {
				continue
			}
			if t.Before(cutoff) {
				reachedCutoff = true
				continue
			}
			cost := e.CostUSD
			if cost == nil {
				cost = e.USD
			}
			model := strings.TrimSpace(e.BotName)
			if model == "" {
				model = "unknown"
			}
			usd := cost.F()
			if usd < 0 {
				usd = 0
			}
			r.Event(model, t, core.Tokens{}, 1, usd, core.SourceBillingAPI)
		}
		cursor = strings.TrimSpace(root.NextCursor)
		if cursor == "" && root.HasMore && len(rows) > 0 {
			cursor = strings.TrimSpace(rows[len(rows)-1].QueryID)
		}
		if cursor == "" || reachedCutoff {
			break
		}
	}
	return nil
}

func parseWhen(v any) (t time.Time, ok bool) {
	switch x := v.(type) {
	case float64:
		return gatewaykit.UnixTime(x), x > 0
	case string:
		var f float64
		if _, err := fmt.Sscanf(x, "%g", &f); err == nil && !strings.ContainsAny(x, "-:T") {
			return gatewaykit.UnixTime(f), f > 0
		}
		return gatewaykit.ParseTime(x)
	}
	return time.Time{}, false
}
