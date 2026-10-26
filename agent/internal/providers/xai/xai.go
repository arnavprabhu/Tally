// Package xai ports CodexBar's xAI provider (Resources/Plugins/xai.js): prepaid
// credit balance and daily spend for the last 30 days from the xAI Management
// API (management-api.x.ai). Requires a Management API key and the team ID —
// inference API keys are not accepted.
package xai

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "xai"

var root = "https://management-api.x.ai/v1/billing/teams/"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "xAI API",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"XAI_MANAGEMENT_API_KEY"},
			DefaultOn:   true,
			Description: "xAI API prepaid credits and daily spend (Management API)",
			Docs:        "tally keys set xai (Management key: console → Settings → Management Keys) + team_id option or XAI_TEAM_ID",
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	team := apikit.Setting(env, "team_id", "XAI_TEAM_ID")
	if team == "" || strings.Contains(team, "/") || team == "." || team == ".." {
		return fmt.Errorf("xai: missing or invalid team ID — set XAI_TEAM_ID or the team_id option")
	}
	base := root + url.PathEscape(team)
	c := apikit.NewClient(env, "xAI", apikit.Bearer(key))
	r.SetAccount(id+":team:"+team, "team …"+tail(team), "", core.BillingAPI)

	var bal struct {
		Total *struct {
			Val any `json:"val"`
		} `json:"total"`
	}
	if err := c.GetJSON(ctx, base+"/prepaid/balance", nil, &bal); err != nil {
		if apikit.IsStatus(err, 401, 403) {
			return fmt.Errorf("xai: Management API key rejected (inference keys are not accepted)")
		}
		return err
	}
	if bal.Total == nil {
		return fmt.Errorf("xai: balance total missing")
	}
	cents, ok := apikit.Num(bal.Total.Val)
	if !ok {
		return fmt.Errorf("xai: balance total.val is not a cent amount")
	}
	// The prepaid ledger reports credit as a negative amount owed.
	balance := -cents / 100
	label := "Prepaid credits"
	var preview struct {
		CoreInvoice *struct {
			AmountAfterVat any `json:"amountAfterVat"`
		} `json:"coreInvoice"`
	}
	if err := c.GetJSON(ctx, base+"/postpaid/invoice/preview", nil, &preview); err == nil && preview.CoreInvoice != nil {
		if inv, ok := apikit.Num(preview.CoreInvoice.AmountAfterVat); ok {
			label = fmt.Sprintf("Prepaid credits (live remaining est. $%.2f)", balance-inv/100)
		}
	}
	r.Balance("credits", label, balance, "usd")

	// Daily spend, last 30 days (UTC).
	now := r.Now()
	start := apikit.DayStart(now).AddDate(0, 0, -29)
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }
	body := map[string]any{
		"analyticsRequest": map[string]any{
			"timeRange": map[string]any{"startTime": stamp(start), "endTime": stamp(now), "timezone": "Etc/GMT"},
			"timeUnit":  "TIME_UNIT_DAY",
			"values":    []any{map[string]any{"name": "usd", "aggregation": "AGGREGATION_SUM"}},
			"groupBy":   []any{},
			"filters":   []any{},
		},
	}
	var usage struct {
		TimeSeries []struct {
			DataPoints []struct {
				Timestamp string    `json:"timestamp"`
				Values    []float64 `json:"values"`
			} `json:"dataPoints"`
		} `json:"timeSeries"`
	}
	if err := c.PostJSON(ctx, base+"/usage", body, nil, &usage); err != nil {
		if apikit.IsStatus(err, 401, 403) {
			return fmt.Errorf("xai: Management API key rejected for usage analytics")
		}
		apikit.Logf(env, "xai: usage history unavailable: %v", err)
		return nil
	}
	for _, s := range usage.TimeSeries {
		for _, pt := range s.DataPoints {
			t, ok := apikit.ParseTime(pt.Timestamp)
			if !ok || len(pt.Values) == 0 || pt.Values[0] < 0 {
				continue
			}
			r.Event("", apikit.DayStart(t), core.Tokens{}, 0, pt.Values[0], core.SourceBillingAPI)
		}
	}
	return nil
}

func tail(s string) string {
	if len(s) <= 6 {
		return s
	}
	return s[len(s)-6:]
}
