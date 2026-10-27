// Package litellm ports CodexBar's LiteLLM plugin for self-hosted LiteLLM proxies:
// /key/info → /user/info or /team/info budgets, /user/daily/activity per-model
// usage, and the /key|user/spend/report fallback for keys without /key/info access.
package litellm

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

// Provider is the registered LiteLLM provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "litellm", Name: "LiteLLM", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"LITELLM_API_KEY"}, DefaultOn: true,
		Description: "LiteLLM proxy budgets, spend and per-model daily activity",
		Docs:        "Self-hosted LiteLLM: key (`tally keys set litellm` or LITELLM_API_KEY) + base URL (options.base_url or LITELLM_BASE_URL)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func baseURL(env *core.Env) string {
	b := gatewaykit.SelfHostedURL(env, "", "LITELLM_BASE_URL")
	return strings.TrimSuffix(b, "/v1")
}

type budgetInfo struct {
	TeamID         string          `json:"team_id"`
	TeamAlias      string          `json:"team_alias"`
	Spend          *gatewaykit.Num `json:"spend"`
	MaxBudget      *gatewaykit.Num `json:"max_budget"`
	BudgetResetAt  string          `json:"budget_reset_at"`
	BudgetDuration string          `json:"budget_duration"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "litellm")
	if err != nil {
		return err
	}
	base := baseURL(env)
	if base == "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("litellm: set the proxy base URL (options.base_url or LITELLM_BASE_URL)")
	}
	c := gatewaykit.NewClient(env, "LiteLLM", gatewaykit.Bearer(key))
	resp, err := c.Get(ctx, base+"/key/info", nil)
	if err != nil {
		return err
	}
	if resp.Status == 401 || resp.Status == 403 || resp.Status == 404 {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return spendReport(ctx, c, base, r)
	}
	var ki struct {
		Info struct {
			UserID string `json:"user_id"`
			TeamID string `json:"team_id"`
		} `json:"info"`
	}
	if err := c.Decode(resp, &ki); err != nil {
		return err
	}
	userID, teamID := strings.TrimSpace(ki.Info.UserID), strings.TrimSpace(ki.Info.TeamID)
	if userID == "" && teamID == "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("LiteLLM: key info did not include a user_id or team_id")
	}
	addBudget := func(window, label string, b budgetInfo) {
		used, lim := b.Spend.F(), b.MaxBudget.F()
		resets := gatewaykit.ParseTimePtr(b.BudgetResetAt)
		if lim > 0 {
			r.Window(window, label, used, lim, "usd", resets)
		} else if used > 0 {
			r.AddLimit(core.Limit{Window: window, Label: label + " spend", Used: core.F64(used), Unit: "usd", ResetsAt: resets})
		}
	}
	if userID != "" {
		var ui struct {
			UserID   string `json:"user_id"`
			UserInfo struct {
				budgetInfo
				UserID    string `json:"user_id"`
				UserEmail string `json:"user_email"`
				UserAlias string `json:"user_alias"`
				Metadata  struct {
					PreferredUsername string `json:"preferred_username"`
				} `json:"metadata"`
			} `json:"user_info"`
			Teams []budgetInfo `json:"teams"`
		}
		if err := c.GetJSON(ctx, base+"/user/info?user_id="+url.QueryEscape(userID), nil, &ui); err != nil {
			r.SetAccount("litellm:"+base+":user:"+userID, userID, "", core.BillingAPI)
			return err
		}
		label := gatewaykit.FirstNonEmpty(ui.UserInfo.UserEmail, ui.UserInfo.UserAlias, ui.UserInfo.Metadata.PreferredUsername, userID)
		r.SetAccount("litellm:"+base+":user:"+userID, label, "", core.BillingAPI)
		addBudget("budget", "Personal budget", ui.UserInfo.budgetInfo)
		for _, t := range ui.Teams {
			if teamID != "" && t.TeamID == teamID {
				addBudget("team_budget", "Team "+gatewaykit.FirstNonEmpty(t.TeamAlias, t.TeamID)+" budget", t)
			}
		}
		if err := activity(ctx, c, base, userID, r); err != nil && env != nil && env.Logf != nil {
			env.Logf("litellm: daily activity unavailable: %v", err)
		}
		return nil
	}
	var ti struct {
		TeamID   string     `json:"team_id"`
		TeamInfo budgetInfo `json:"team_info"`
	}
	if err := c.GetJSON(ctx, base+"/team/info?team_id="+url.QueryEscape(teamID), nil, &ti); err != nil {
		r.SetAccount("litellm:"+base+":team:"+teamID, teamID, "", core.BillingAPI)
		return err
	}
	r.SetAccount("litellm:"+base+":team:"+teamID, gatewaykit.FirstNonEmpty(ti.TeamInfo.TeamAlias, teamID), "", core.BillingAPI)
	addBudget("team_budget", "Team budget", ti.TeamInfo)
	return nil
}

// spendReport books month-to-date spend from /key/spend/report (or /user/spend/report).
func spendReport(ctx context.Context, c *gatewaykit.Client, base string, r *gatewaykit.Result) error {
	now := r.Now()
	start := gatewaykit.MonthStart(now)
	q := "?start_date=" + start.Format("2006-01-02") + "&end_date=" + now.Format("2006-01-02")
	var rows []struct {
		TotalCost *gatewaykit.Num `json:"total_cost"`
	}
	resp, err := c.Get(ctx, base+"/key/spend/report"+q, nil)
	if err != nil {
		return err
	}
	if resp.Status == 401 || resp.Status == 403 || resp.Status == 404 {
		if resp, err = c.Get(ctx, base+"/user/spend/report"+q, nil); err != nil {
			return err
		}
	}
	if err := c.Decode(resp, &rows); err != nil {
		return err
	}
	var used float64
	for _, row := range rows {
		used += row.TotalCost.F()
	}
	r.Event("", start, core.Tokens{}, 0, used, core.SourceBillingAPI)
	return nil
}

type metrics struct {
	Spend                    *gatewaykit.Num `json:"spend"`
	PromptTokens             *gatewaykit.Num `json:"prompt_tokens"`
	CompletionTokens         *gatewaykit.Num `json:"completion_tokens"`
	CacheReadInputTokens     *gatewaykit.Num `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *gatewaykit.Num `json:"cache_creation_input_tokens"`
	APIRequests              *gatewaykit.Num `json:"api_requests"`
}

// activity books per-day per-model usage from /user/daily/activity (last 30 days).
func activity(ctx context.Context, c *gatewaykit.Client, base, userID string, r *gatewaykit.Result) error {
	now := r.Now()
	end := now.Format("2006-01-02")
	start := now.AddDate(0, 0, -29).Format("2006-01-02")
	for page := 1; page <= 3; page++ {
		u := fmt.Sprintf("%s/user/daily/activity?user_id=%s&start_date=%s&end_date=%s&page=%d&page_size=1000",
			base, url.QueryEscape(userID), start, end, page)
		var root struct {
			Results []struct {
				Date      string `json:"date"`
				Breakdown struct {
					Models map[string]struct {
						metrics
						Metrics *metrics `json:"metrics"`
					} `json:"models"`
				} `json:"breakdown"`
			} `json:"results"`
			Metadata struct {
				TotalPages *gatewaykit.Num `json:"total_pages"`
				HasMore    *bool           `json:"has_more"`
			} `json:"metadata"`
		}
		if err := c.GetJSON(ctx, u, nil, &root); err != nil {
			return err
		}
		for _, row := range root.Results {
			day, ok := gatewaykit.ParseTime(row.Date)
			if !ok {
				continue
			}
			for model, v := range row.Breakdown.Models {
				m := v.metrics
				if v.Metrics != nil {
					m = *v.Metrics
				}
				tok := core.Tokens{Input: m.PromptTokens.I(), Output: m.CompletionTokens.I(),
					CacheRead: m.CacheReadInputTokens.I(), CacheWrite: m.CacheCreationInputTokens.I()}
				r.Event(model, day, tok, int(m.APIRequests.I()), m.Spend.F(), core.SourceProviderAPI)
			}
		}
		more := root.Metadata.HasMore != nil && *root.Metadata.HasMore
		if !more && float64(page) >= root.Metadata.TotalPages.F() {
			return nil
		}
	}
	return nil
}
