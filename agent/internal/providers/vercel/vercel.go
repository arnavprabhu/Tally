// Package vercel ports CodexBar's Vercel AI Gateway plugins: GET /v1/credits on
// ai-gateway.vercel.sh (AI Gateway key) and, when a Vercel access token + team ID
// are configured, the personal AI Gateway budget from api.vercel.com.
package vercel

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const (
	defaultGatewayBase = "https://ai-gateway.vercel.sh"
	defaultAPIBase     = "https://api.vercel.com"
)

// Provider is the registered Vercel AI Gateway provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "vercel", Name: "Vercel AI Gateway", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"AI_GATEWAY_API_KEY"}, DefaultOn: true,
		Description: "Vercel AI Gateway credit balance and personal budget",
		Docs:        "AI Gateway key (`tally keys set vercel` or AI_GATEWAY_API_KEY); optional personal budget via VERCEL_ACCESS_TOKEN + VERCEL_TEAM_ID (or options.access_token / options.team_id)",
	},
	DetectFn: func(env *core.Env) bool {
		return gatewaykit.Key(env) != "" || (accessToken(env) != "" && teamID(env) != "")
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func accessToken(env *core.Env) string {
	return gatewaykit.Setting(env, "access_token", "VERCEL_ACCESS_TOKEN")
}
func teamID(env *core.Env) string { return gatewaykit.Setting(env, "team_id", "VERCEL_TEAM_ID") }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key := gatewaykit.Key(env)
	tok, team := accessToken(env), teamID(env)
	if key == "" && (tok == "" || team == "") {
		_, err := gatewaykit.RequireKey(env, "vercel")
		return err
	}
	if key != "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
	}
	var firstErr error
	if tok != "" && team != "" {
		if err := budget(ctx, env, r, tok, team); err != nil {
			firstErr = err
		}
	}
	if key != "" {
		c := gatewaykit.NewClient(env, "Vercel AI Gateway", gatewaykit.Bearer(key))
		var d struct {
			Balance   *gatewaykit.Num `json:"balance"`
			TotalUsed *gatewaykit.Num `json:"total_used"`
		}
		base, err := gatewaykit.BaseURL(env, defaultGatewayBase)
		if err != nil {
			return err
		}
		if err := c.GetJSON(ctx, base+"/v1/credits", nil, &d); err != nil {
			return err
		}
		if d.Balance == nil {
			return fmt.Errorf("Vercel AI Gateway: unrecognized credit balance")
		}
		r.Balance("credits", "Available balance", d.Balance.F(), "usd")
		if d.TotalUsed != nil {
			r.AddLimit(core.Limit{Window: "lifetime_spend", Label: "Lifetime spend", Used: core.F64(d.TotalUsed.F()), Unit: "usd"})
		}
	}
	return firstErr
}

func budget(ctx context.Context, env *core.Env, r *gatewaykit.Result, tok, team string) error {
	base := gatewaykit.Setting(env, "api_base_url")
	if base == "" {
		base = defaultAPIBase
	}
	// The override receives the Vercel access token: only vercel.com hosts (or loopback).
	if err := safehttp.CheckVendorURL(base, "vercel.com"); err != nil {
		return fmt.Errorf("Vercel: api_base_url: %w", err)
	}
	c := gatewaykit.NewClient(env, "Vercel", gatewaykit.Bearer(tok))
	var u struct {
		User struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := c.GetJSON(ctx, base+"/v2/user", nil, &u); err != nil {
		return err
	}
	if u.User.ID == "" {
		return fmt.Errorf("Vercel: unrecognized user response")
	}
	r.SetAccount("vercel:user:"+u.User.ID, gatewaykit.FirstNonEmpty(u.User.Email, team), "", core.BillingAPI)
	type budgetT struct {
		ScopeType     string          `json:"scopeType"`
		ScopeID       string          `json:"scopeId"`
		Active        bool            `json:"active"`
		Archived      bool            `json:"archived"`
		Source        string          `json:"source"`
		LimitAmount   *gatewaykit.Num `json:"limitAmount"`
		CurrentSpend  *gatewaykit.Num `json:"currentSpend"`
		RefreshPeriod string          `json:"refreshPeriod"`
	}
	var matches []budgetT
	cursor := ""
	for page := 0; page < 20; page++ {
		q := "teamId=" + url.QueryEscape(team) + "&scopeType=user&limit=200"
		if cursor != "" {
			q += "&cursor=" + url.QueryEscape(cursor)
		}
		var body struct {
			Budgets    []budgetT `json:"budgets"`
			NextCursor *string   `json:"nextCursor"`
		}
		if err := c.GetJSON(ctx, base+"/ai-gateway/budgets/list?"+q, nil, &body); err != nil {
			return err
		}
		for _, b := range body.Budgets {
			if b.ScopeType != "user" || (b.ScopeID != u.User.ID && b.ScopeID != "usr_"+u.User.ID) {
				continue
			}
			if b.Active && !b.Archived {
				matches = append(matches, b)
			}
		}
		if body.NextCursor == nil || *body.NextCursor == "" || *body.NextCursor == cursor {
			break
		}
		cursor = *body.NextCursor
	}
	var custom []budgetT
	for _, b := range matches {
		if b.Source != "default" {
			custom = append(custom, b)
		}
	}
	if len(custom) > 0 {
		matches = custom
	}
	if len(matches) == 0 {
		return nil
	}
	b := matches[0]
	if b.LimitAmount == nil || b.LimitAmount.F() <= 0 {
		return fmt.Errorf("Vercel: unrecognized personal budget")
	}
	now := r.Now()
	var end time.Time
	window := "budget"
	switch b.RefreshPeriod {
	case "daily":
		end, window = gatewaykit.DayStart(now).AddDate(0, 0, 1), "daily"
	case "weekly":
		wd := (int(now.Weekday()) + 6) % 7
		end, window = gatewaykit.DayStart(now).AddDate(0, 0, 7-wd), "weekly"
	case "monthly":
		end, window = gatewaykit.NextMonth(now), "monthly"
	}
	r.Window(window, "Personal budget", b.CurrentSpend.F(), b.LimitAmount.F(), "usd", gatewaykit.TimePtr(end))
	return nil
}
