// Package kimi ports CodexBar's Kimi Code provider (API-key method): the Kimi
// For Coding subscription quota from GET https://api.kimi.com/coding/v1/usages
// (China, default) or https://api.kimi.ai/coding/v1/usages (international).
// Supports both the count-based response (usage + limits[]) and the newer ratio
// pools (usages.limit_5h / limit_7d / limit_month_total).
package kimi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "kimi"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Kimi Code",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"KIMI_CODE_API_KEY"},
			DefaultOn:   true,
			Description: "Kimi For Coding plan: 5-hour, weekly and monthly quota",
			Docs:        "tally keys set kimi (Kimi Code console API key); region option = china (default) | international",
		},
		Fetch: fetch,
	})
}

// plan names for membership levels (CodexBar KimiModels.swift) and list prices (USD/month, approximate).
var levelNames = map[string]string{
	"LEVEL_FREE":         "Adagio",
	"LEVEL_TRIAL":        "Andante",
	"LEVEL_BASIC":        "Moderato",
	"LEVEL_INTERMEDIATE": "Allegretto",
	"LEVEL_ADVANCED":     "Allegro",
}

// baseURL returns the API base; an override receives the API key, so it must stay on
// kimi.com / kimi.ai over https (or be an exact loopback host).
func baseURL(env *core.Env) (string, error) {
	if b := apikit.Setting(env, "base_url", "KIMI_CODE_BASE_URL"); b != "" {
		if err := safehttp.CheckVendorURL(b, "kimi.com", "kimi.ai"); err != nil {
			return "", fmt.Errorf("kimi: base_url: %w", err)
		}
		return strings.TrimRight(b, "/"), nil
	}
	switch strings.ToLower(apikit.Setting(env, "region")) {
	case "international", "intl", "global":
		return "https://api.kimi.ai/coding/v1", nil
	}
	return "https://api.kimi.com/coding/v1", nil
}

type detail struct {
	Limit     any    `json:"limit"`
	Used      any    `json:"used"`
	Remaining any    `json:"remaining"`
	ResetTime string `json:"resetTime"`
	ResetAt   string `json:"resetAt"`
	ResetSn   string `json:"reset_time"`
}

func (d *detail) reset() *time.Time {
	for _, s := range []string{d.ResetTime, d.ResetAt, d.ResetSn} {
		if t := apikit.ParseTimePtr(s); t != nil {
			return t
		}
	}
	return nil
}

// counts returns used/limit from a count detail (used may be derived from remaining).
func (d *detail) counts() (used, limit float64, ok bool) {
	if d == nil {
		return 0, 0, false
	}
	limit, ok = apikit.Num(d.Limit)
	if !ok || limit <= 0 {
		return 0, 0, false
	}
	if u, ok := apikit.Num(d.Used); ok {
		return u, limit, true
	}
	if rem, ok := apikit.Num(d.Remaining); ok {
		return limit - rem, limit, true
	}
	return 0, 0, false
}

type pool struct {
	UsedRatio *float64 `json:"used_ratio"`
	ResetTime string   `json:"reset_time"`
}

type usageResponse struct {
	Usage  *detail `json:"usage"`
	Usages *struct {
		Session *pool `json:"limit_5h"`
		Weekly  *pool `json:"limit_7d"`
		Monthly *pool `json:"limit_month_total"`
	} `json:"usages"`
	Limits []struct {
		Window struct {
			Duration int    `json:"duration"`
			TimeUnit string `json:"timeUnit"`
		} `json:"window"`
		Detail detail `json:"detail"`
	} `json:"limits"`
	User *struct {
		Membership *struct {
			Level string `json:"level"`
		} `json:"membership"`
	} `json:"user"`
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	base, err := baseURL(env)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Kimi Code", apikit.Bearer(key))
	var resp usageResponse
	if err := c.GetJSON(ctx, base+"/usages", nil, &resp); err != nil {
		return err
	}
	plan := ""
	if resp.User != nil && resp.User.Membership != nil {
		lvl := strings.TrimSpace(resp.User.Membership.Level)
		plan = levelNames[lvl]
		if plan == "" && lvl != "" && lvl != "LEVEL_UNSPECIFIED" {
			plan = lvl
		}
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)

	added := map[string]bool{}
	addPool := func(window, label string, p *pool) {
		if p == nil || p.UsedRatio == nil || *p.UsedRatio < 0 {
			return
		}
		r.Percent(window, label, apikit.Clamp(*p.UsedRatio, 0, 1)*100, apikit.ParseTimePtr(p.ResetTime))
		added[window] = true
	}
	if resp.Usages != nil {
		addPool("session", "5-hour", resp.Usages.Session)
		addPool("weekly", "Weekly", resp.Usages.Weekly)
		addPool("monthly", "Monthly total usage", resp.Usages.Monthly)
	}
	// Legacy count-based windows, only where no ratio pool reported the same window.
	if !added["weekly"] {
		if used, limit, ok := resp.Usage.counts(); ok {
			r.Window("weekly", "Weekly requests", used, limit, "requests", resp.Usage.reset())
			added["weekly"] = true
		}
	}
	for _, l := range resp.Limits {
		mult := map[string]int{"TIME_UNIT_MINUTE": 1, "TIME_UNIT_HOUR": 60, "TIME_UNIT_DAY": 1440}[l.Window.TimeUnit]
		minutes := l.Window.Duration * mult
		window := apikit.WindowName(minutes)
		if window == "" || added[window] {
			continue
		}
		d := l.Detail
		if used, limit, ok := d.counts(); ok {
			r.Window(window, apikit.WindowLabel(minutes)+" requests", used, limit, "requests", d.reset())
			added[window] = true
		}
	}
	if len(added) == 0 {
		return fmt.Errorf("kimi: usage response had no quota windows")
	}
	return nil
}
