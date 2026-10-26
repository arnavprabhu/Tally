// Package minimax ports CodexBar's MiniMax provider (API-token path): Coding /
// Token Plan quota windows from api.minimax.io/v1/token_plan/remains, falling back
// to /v1/api/openplatform/coding_plan/remains; the China mainland host
// (api.minimaxi.com) is retried when the global host rejects the token.
package minimax

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "minimax"

const (
	tokenPlanPath  = "/v1/token_plan/remains"
	codingPlanPath = "/v1/api/openplatform/coding_plan/remains"
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "MiniMax",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"MINIMAX_CODING_API_KEY", "MINIMAX_API_KEY"},
			DefaultOn:   true,
			Description: "MiniMax Coding / Token Plan quota windows",
			Docs:        "tally keys set minimax (Coding Plan key sk-cp-…); region option = global (default) | cn",
		},
		Fetch: fetch,
	})
}

func apiBase(region string) string {
	if region == "cn" {
		return "https://api.minimaxi.com"
	}
	return "https://api.minimax.io"
}

type modelRemains struct {
	ModelName                   string   `json:"model_name"`
	CurrentIntervalTotalCount   *float64 `json:"current_interval_total_count"`
	CurrentIntervalUsageCount   *float64 `json:"current_interval_usage_count"` // remaining, despite the name
	StartTime                   *float64 `json:"start_time"`
	EndTime                     *float64 `json:"end_time"`
	RemainsTime                 *float64 `json:"remains_time"`
	CurrentIntervalRemainingPct *float64 `json:"current_interval_remaining_percent"`
	CurrentWeeklyTotalCount     *float64 `json:"current_weekly_total_count"`
	CurrentWeeklyUsageCount     *float64 `json:"current_weekly_usage_count"` // remaining
	WeeklyStartTime             *float64 `json:"weekly_start_time"`
	WeeklyEndTime               *float64 `json:"weekly_end_time"`
	WeeklyRemainsTime           *float64 `json:"weekly_remains_time"`
	CurrentWeeklyRemainingPct   *float64 `json:"current_weekly_remaining_percent"`
	CurrentIntervalStatus       *float64 `json:"current_interval_status"`
	CurrentWeeklyStatus         *float64 `json:"current_weekly_status"`
}

type planData struct {
	BaseResp *struct {
		StatusCode *float64 `json:"status_code"`
		StatusMsg  string   `json:"status_msg"`
	} `json:"base_resp"`
	CurrentSubscribeTitle string `json:"current_subscribe_title"`
	PlanName              string `json:"plan_name"`
	ComboTitle            string `json:"combo_title"`
	CurrentPlanTitle      string `json:"current_plan_title"`
	CurrentComboCard      *struct {
		Title string `json:"title"`
	} `json:"current_combo_card"`
	ModelRemains []modelRemains `json:"model_remains"`
	Services     []struct {
		ServiceType string   `json:"service_type"`
		WindowType  string   `json:"window_type"`
		TimeRange   string   `json:"time_range"`
		Usage       *float64 `json:"usage"`
		Limit       *float64 `json:"limit"`
		Percent     any      `json:"percent"`
	} `json:"services"`
}

type errInvalid struct{}

func (errInvalid) Error() string { return "minimax: API token rejected" }

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	region := strings.ToLower(apikit.Setting(env, "region", "MINIMAX_REGION"))
	if region == "china" || region == "chinamainland" {
		region = "cn"
	}
	c := apikit.NewClient(env, "MiniMax", map[string]string{
		"Authorization": "Bearer " + key,
		"MM-API-Source": "Tally",
	})
	data, err := fetchRegion(ctx, c, apiBase(region))
	if _, invalid := err.(errInvalid); invalid && region != "cn" {
		data, err = fetchRegion(ctx, c, apiBase("cn"))
	}
	if err != nil {
		return err
	}
	plan := firstNonEmpty(data.CurrentSubscribeTitle, data.PlanName, data.ComboTitle, data.CurrentPlanTitle)
	if plan == "" && data.CurrentComboCard != nil {
		plan = data.CurrentComboCard.Title
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)
	now := r.Now()
	n := 0
	if len(data.ModelRemains) > 0 {
		for i, m := range data.ModelRemains {
			svc := serviceName(m.ModelName)
			prefix := ""
			if i > 0 || !isText(m.ModelName) {
				prefix = slug(svc) + "_"
			}
			if addWindow(r, now, prefix, svc, m.CurrentIntervalTotalCount, m.CurrentIntervalUsageCount, m.CurrentIntervalRemainingPct, m.CurrentIntervalStatus, m.StartTime, m.EndTime, m.RemainsTime, false) {
				n++
			}
			if isText(m.ModelName) && addWindow(r, now, prefix, svc, m.CurrentWeeklyTotalCount, m.CurrentWeeklyUsageCount, m.CurrentWeeklyRemainingPct, m.CurrentWeeklyStatus, m.WeeklyStartTime, m.WeeklyEndTime, m.WeeklyRemainsTime, true) {
				n++
			}
		}
	}
	for _, s := range data.Services {
		if s.Usage == nil || s.Limit == nil || *s.Limit <= 0 || s.ServiceType == "" {
			continue
		}
		w := slug(s.ServiceType + "_" + s.WindowType)
		r.Window(w, strings.TrimSpace(s.ServiceType+" "+s.WindowType), *s.Usage, *s.Limit, "requests", nil)
		n++
	}
	if n == 0 {
		return fmt.Errorf("minimax: missing coding plan data")
	}
	return nil
}

func fetchRegion(ctx context.Context, c *apikit.Client, base string) (*planData, error) {
	var lastErr error
	for i, path := range []string{tokenPlanPath, codingPlanPath} {
		resp, err := c.Do(ctx, apikit.Request{URL: base + path, Headers: map[string]string{"Content-Type": "application/json"}})
		if err != nil {
			return nil, err
		}
		if resp.Status == 401 || resp.Status == 403 {
			lastErr = errInvalid{}
			continue
		}
		if !resp.OK() {
			lastErr = &apikit.StatusError{Name: "MiniMax", Status: resp.Status}
			if i == 0 && resp.Status == 404 {
				continue
			}
			continue
		}
		d, err := parse(resp.Body)
		if err != nil {
			if _, inv := err.(errInvalid); inv {
				lastErr = err
				continue
			}
			lastErr = err
			continue
		}
		return d, nil
	}
	return nil, lastErr
}

func parse(body []byte) (*planData, error) {
	var env struct {
		BaseResp *struct {
			StatusCode *float64 `json:"status_code"`
			StatusMsg  string   `json:"status_msg"`
		} `json:"base_resp"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("minimax: invalid JSON")
	}
	var d planData
	raw := body
	if len(env.Data) > 0 && string(env.Data) != "null" {
		raw = env.Data
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("minimax: unexpected response shape")
	}
	br := d.BaseResp
	if br == nil {
		br = env.BaseResp
	}
	if br != nil && br.StatusCode != nil && *br.StatusCode != 0 {
		msg := strings.ToLower(br.StatusMsg)
		if *br.StatusCode == 1004 || strings.Contains(msg, "login") || strings.Contains(msg, "cookie") || msg == "invalid api key" {
			return nil, errInvalid{}
		}
		return nil, fmt.Errorf("minimax: %s", firstNonEmpty(br.StatusMsg, fmt.Sprintf("status %v", *br.StatusCode)))
	}
	if len(d.ModelRemains) == 0 && len(d.Services) == 0 {
		return nil, fmt.Errorf("minimax: missing coding plan data")
	}
	return &d, nil
}

func epoch(v *float64) *time.Time {
	if v == nil || *v < 1e9 {
		return nil
	}
	t := apikit.UnixTime(*v)
	return &t
}

// addWindow adds one interval/weekly window. remaining is the *_usage_count field.
func addWindow(r *apikit.Result, now time.Time, prefix, svc string, total, remaining, remainingPct, status, start, end, remains *float64, weekly bool) bool {
	// Status 3 with an empty quota marks a lane excluded from (or unlimited in) the plan.
	if status != nil && *status == 3 && zero(total) && zero(remaining) && remainingPct != nil && *remainingPct >= 100 {
		return false
	}
	var resets *time.Time
	if e := epoch(end); e != nil && e.After(now) {
		resets = e
	} else if remains != nil && *remains > 0 {
		sec := *remains
		if sec > 1e6 {
			sec /= 1000
		}
		resets = apikit.TimePtr(now.Add(time.Duration(sec) * time.Second))
	}
	minutes := 0
	if s, e := epoch(start), epoch(end); s != nil && e != nil && e.After(*s) {
		minutes = int(e.Sub(*s).Minutes())
	}
	window := "weekly"
	label := svc + " weekly"
	if !weekly {
		window = apikit.WindowName(minutes)
		if window == "" || minutes < 1440 {
			window = "session" // MiniMax's rolling interval (5-hour on Coding Plans)
		}
		label = strings.TrimSpace(svc + " " + apikit.WindowLabel(minutes))
	}
	window = prefix + window
	if remainingPct != nil {
		r.Percent(window, label, 100-*remainingPct, resets)
		return true
	}
	if total == nil || *total <= 0 || remaining == nil {
		return false
	}
	used := max(0, *total-*remaining)
	r.Window(window, label, used, *total, "requests", resets)
	return true
}

func zero(v *float64) bool { return v == nil || *v == 0 }

func isText(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	return l == "general" || strings.HasPrefix(l, "minimax-m") || strings.Contains(l, "text") || strings.HasPrefix(l, "abab")
}

func serviceName(name string) string {
	l := strings.ToLower(strings.TrimSpace(name))
	switch {
	case l == "general":
		return "Text"
	case l == "video":
		return "Video"
	case isText(name):
		return "Text"
	case strings.Contains(l, "speech"):
		return "Speech"
	case strings.Contains(l, "hailuo") && strings.Contains(l, "fast"):
		return "Image to Video"
	case strings.Contains(l, "hailuo"):
		return "Text to Video"
	case strings.Contains(l, "image"):
		return "Image"
	case strings.Contains(l, "music"):
		return "Music"
	}
	return strings.TrimSpace(name)
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}
