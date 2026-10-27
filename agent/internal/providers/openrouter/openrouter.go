// Package openrouter ports CodexBar's OpenRouter provider (Resources/Plugins/openrouter.js):
// credit balance (/credits), API-key limit (/key) and — with a Management API key —
// per-model daily activity for the last 30 completed UTC days (/activity).
package openrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const (
	id          = "openrouter"
	defaultBase = "https://openrouter.ai/api/v1"
	activityURL = "https://openrouter.ai/api/v1/activity"
	// aggregateModel is the model of the per-day aggregate bucket booked when per-model
	// activity is unavailable (the runtime normalizes "" to "unknown").
	aggregateModel = ""
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "OpenRouter",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"OPENROUTER_API_KEY"},
			DefaultOn:   true,
			Description: "OpenRouter credits, API-key limit and per-model spend (activity needs a Management key)",
			Docs:        "tally keys set openrouter (regular or Management API key); optional OPENROUTER_MANAGEMENT_API_KEY for activity",
		},
		Fetch: fetch,
	})
}

type keyData struct {
	Label           string   `json:"label"`
	Limit           *float64 `json:"limit"`
	LimitRemaining  *float64 `json:"limit_remaining"`
	LimitReset      *string  `json:"limit_reset"`
	Usage           *float64 `json:"usage"`
	UsageDaily      *float64 `json:"usage_daily"`
	UsageWeekly     *float64 `json:"usage_weekly"`
	UsageMonthly    *float64 `json:"usage_monthly"`
	IsManagementKey bool     `json:"is_management_key"`
	IsFreeTier      bool     `json:"is_free_tier"`
}

type activityRow struct {
	Date               string   `json:"date"`
	Model              string   `json:"model"`
	ModelPermaslug     string   `json:"model_permaslug"`
	EndpointID         string   `json:"endpoint_id"`
	ProviderName       string   `json:"provider_name"`
	WorkspaceID        string   `json:"workspace_id"`
	PromptTokens       float64  `json:"prompt_tokens"`
	CompletionTokens   float64  `json:"completion_tokens"`
	ReasoningTokens    *float64 `json:"reasoning_tokens"`
	Requests           float64  `json:"requests"`
	Usage              float64  `json:"usage"`
	ByokUsageInference *float64 `json:"byok_usage_inference"`
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	base := strings.TrimRight(apikit.Setting(env, "base_url", "OPENROUTER_API_URL"), "/")
	if base == "" {
		base = defaultBase
	} else if err := safehttp.CheckOverride(base, defaultBase); err != nil {
		// The override receives the API key: only openrouter.ai hosts (or loopback).
		return fmt.Errorf("openrouter: base_url: %w", err)
	}
	headers := apikit.Bearer(key)
	headers["X-Title"] = firstNonEmpty(apikit.Setting(env, "x_title", "OPENROUTER_X_TITLE"), "Tally")
	if ref := apikit.Setting(env, "http_referer", "OPENROUTER_HTTP_REFERER"); ref != "" {
		headers["HTTP-Referer"] = ref
	}
	c := apikit.NewClient(env, "OpenRouter", headers)
	r.SetKeyAccount(key, "", core.BillingAPI)

	var errs []string

	// Credits belong to the API-key account.
	var credits struct {
		Data *struct {
			TotalCredits *float64 `json:"total_credits"`
			TotalUsage   *float64 `json:"total_usage"`
		} `json:"data"`
	}
	creditsOK := false
	if err := c.GetJSON(ctx, base+"/credits", nil, &credits); err != nil {
		errs = append(errs, "credits: "+err.Error())
	} else if credits.Data != nil && credits.Data.TotalCredits != nil && credits.Data.TotalUsage != nil {
		total, used := *credits.Data.TotalCredits, *credits.Data.TotalUsage
		r.Window("credits", "Credits", used, total, "usd", nil)
		creditsOK = true
	}

	var kd struct {
		Data *keyData `json:"data"`
	}
	keyOK := false
	if err := c.GetJSON(ctx, base+"/key", nil, &kd); err != nil {
		errs = append(errs, "key: "+err.Error())
	} else if kd.Data != nil {
		keyOK = true
		addKeyLimit(r, kd.Data)
	}

	isOfficial := base == defaultBase
	mgmt := apikit.Setting(env, "management_key", "OPENROUTER_MANAGEMENT_API_KEY")
	primaryMgmt := isOfficial && keyOK && kd.Data.IsManagementKey
	activityOK := false
	if mgmt != "" || primaryMgmt {
		actKey := key
		if mgmt != "" {
			actKey = mgmt
		}
		// A management credential never follows a user-configured base URL.
		ac := apikit.NewClient(env, "OpenRouter activity", apikit.Bearer(actKey))
		if err := fetchActivity(ctx, ac, r); err != nil {
			errs = append(errs, "activity: "+err.Error())
		} else {
			activityOK = true
		}
	}
	// Without per-model activity, book this key's spend for today (UTC) as one
	// aggregate bucket. usage_daily resets at 00:00 UTC, so the day's last sync wins.
	if !activityOK && keyOK && !kd.Data.IsManagementKey && kd.Data.UsageDaily != nil {
		r.Event(aggregateModel, apikit.DayStart(r.Now()), core.Tokens{}, 0, *kd.Data.UsageDaily, core.SourceBillingAPI)
	}

	if !creditsOK && !keyOK && !activityOK {
		return fmt.Errorf("openrouter: %s", strings.Join(errs, "; "))
	}
	return nil
}

func addKeyLimit(r *apikit.Result, k *keyData) {
	if k.Limit == nil || *k.Limit <= 0 {
		return
	}
	limit := *k.Limit
	var used float64
	switch {
	case k.LimitRemaining != nil:
		rem := apikit.Clamp(*k.LimitRemaining, 0, limit)
		used = limit - rem
	default:
		if w := resetUsage(k); w != nil {
			used = *w
		} else if k.Usage != nil {
			used = *k.Usage
		}
	}
	reset := ""
	if k.LimitReset != nil {
		reset = strings.TrimSpace(*k.LimitReset)
	}
	window, label := "key_limit", "API key limit"
	var resets *time.Time
	now := r.Now()
	switch reset {
	case "daily":
		window, label = "daily", "API key daily limit"
		resets = apikit.TimePtr(apikit.DayStart(now).AddDate(0, 0, 1))
	case "weekly":
		window, label = "weekly", "API key weekly limit"
		resets = apikit.TimePtr(apikit.NextWeekUTC(now))
	case "monthly":
		window, label = "monthly", "API key monthly limit"
		resets = apikit.TimePtr(apikit.NextMonth(now))
	}
	r.Window(window, label, used, limit, "usd", resets)
}

func resetUsage(k *keyData) *float64 {
	if k.LimitReset == nil {
		return nil
	}
	switch strings.TrimSpace(*k.LimitReset) {
	case "daily":
		return k.UsageDaily
	case "weekly":
		return k.UsageWeekly
	case "monthly":
		return k.UsageMonthly
	}
	return nil
}

func fetchActivity(ctx context.Context, c *apikit.Client, r *apikit.Result) error {
	now := r.Now()
	latest := now.Add(-24 * time.Hour).Format("2006-01-02")
	cutoff := now.Add(-24*time.Hour).AddDate(0, 0, -29).Format("2006-01-02")
	var rows []activityRow
	for _, u := range []string{activityURL, activityURL + "?date=" + url.QueryEscape(latest)} {
		var payload struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := c.GetJSON(ctx, u, nil, &payload); err != nil {
			if apikit.IsStatus(err, 403) {
				return fmt.Errorf("management API key required")
			}
			return err
		}
		for _, raw := range payload.Data {
			var row activityRow
			if json.Unmarshal(raw, &row) == nil {
				rows = append(rows, row)
			}
		}
	}
	// Days covered by activity replace any aggregate booked for them while activity was
	// unavailable (see fetch): emit a zero for the aggregate bucket of every covered day.
	// The runtime only applies a zero to a bucket it already reported, so this costs
	// nothing when there was no aggregate.
	for d, _ := time.Parse("2006-01-02", cutoff); d.Format("2006-01-02") <= latest; d = d.AddDate(0, 0, 1) {
		r.Event(aggregateModel, d, core.Tokens{}, 0, 0, core.SourceBillingAPI)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		date := strings.TrimSpace(row.Date)
		if len(date) < 10 {
			continue
		}
		date = date[:10]
		if date > latest || date < cutoff {
			continue
		}
		day, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		model := strings.TrimSpace(row.ModelPermaslug)
		if model == "" {
			model = strings.TrimSpace(row.Model)
		}
		ident := strings.Join([]string{date, model, row.EndpointID, row.ProviderName, row.WorkspaceID}, "\x00")
		if seen[ident] {
			continue
		}
		seen[ident] = true
		tok := core.Tokens{Input: int64(row.PromptTokens), Output: int64(row.CompletionTokens)}
		if row.ReasoningTokens != nil {
			// OpenRouter counts reasoning inside completion tokens (CodexBar keeps
			// totals = prompt + completion); split it out without double counting.
			tok.Reasoning = min(int64(*row.ReasoningTokens), tok.Output)
			tok.Output -= tok.Reasoning
		}
		cost := row.Usage
		if row.ByokUsageInference != nil {
			cost += *row.ByokUsageInference
		}
		r.Event(model, day, tok, int(row.Requests), cost, core.SourceBillingAPI)
	}
	return nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
