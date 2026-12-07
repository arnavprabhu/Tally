// Package zai ports CodexBar's z.ai / GLM Coding Plan provider (Resources/Plugins/zai.js):
// plan quota windows from /api/monitor/usage/quota/limit, hourly per-model token
// usage from /api/monitor/usage/model-usage, and (BigModel CN only) the
// pay-as-you-go account balance.
package zai

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "zai"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "z.ai / GLM Coding Plan",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"Z_AI_API_KEY", "BIGMODEL_API_KEY", "ZHIPU_API_KEY", "ZHIPUAI_API_KEY", "GLM_API_KEY"},
			DefaultOn:   true,
			Description: "z.ai / BigModel GLM Coding Plan quotas and hourly per-model tokens",
			Docs:        "tally keys set zai; region option/Z_AI_REGION = global (default) | bigmodel-cn; team scope via Z_AI_USAGE_SCOPE=team + Z_AI_ORGANIZATION + Z_AI_PROJECT",
		},
		Fetch: fetch,
	})
}

type limit struct {
	Type          string  `json:"type"`
	Unit          int     `json:"unit"`
	Number        int     `json:"number"`
	Percentage    float64 `json:"percentage"`
	Usage         *int64  `json:"usage"`
	CurrentValue  *int64  `json:"currentValue"`
	Remaining     *int64  `json:"remaining"`
	NextResetTime *int64  `json:"nextResetTime"`
}

var unitMinutes = map[int]int{1: 1440, 3: 60, 5: 1, 6: 10080}

func (l limit) minutes() int {
	if m, ok := unitMinutes[l.Unit]; ok && l.Number > 0 {
		return l.Number * m
	}
	return 0
}

func (l limit) percent() float64 {
	p := l.Percentage
	if l.Usage != nil && *l.Usage > 0 {
		var used *int64
		if l.Remaining != nil {
			u := *l.Usage - *l.Remaining
			if l.CurrentValue != nil && *l.CurrentValue > u {
				u = *l.CurrentValue
			}
			used = &u
		} else if l.CurrentValue != nil {
			used = l.CurrentValue
		}
		if used != nil {
			p = float64(min(max(*used, 0), *l.Usage)) / float64(*l.Usage) * 100
		}
	}
	return apikit.Clamp(p, 0, 100)
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	region := strings.ToLower(apikit.Setting(env, "region", "Z_AI_REGION"))
	if region == "" {
		region = "global"
	}
	if region != "global" && region != "bigmodel-cn" {
		return fmt.Errorf("zai: unsupported region %q (global | bigmodel-cn)", region)
	}
	scope := strings.ToLower(apikit.Setting(env, "usage_scope", "Z_AI_USAGE_SCOPE"))
	org := apikit.Setting(env, "organization", "Z_AI_ORGANIZATION", "Z_AI_BIGMODEL_ORGANIZATION")
	project := apikit.Setting(env, "project", "Z_AI_PROJECT", "Z_AI_BIGMODEL_PROJECT")
	headers := apikit.Bearer(key)
	if scope == "team" {
		if org == "" || project == "" {
			return fmt.Errorf("zai: team scope needs organization and project")
		}
		headers["Bigmodel-Organization"] = org
		headers["Bigmodel-Project"] = project
	}
	base := "https://api.z.ai"
	if region == "bigmodel-cn" {
		base = "https://open.bigmodel.cn"
	}
	quotaURL := firstNonEmpty(apikit.Setting(env, "quota_endpoint", "Z_AI_QUOTA_ENDPOINT", "Z_AI_QUOTA_URL"), base+"/api/monitor/usage/quota/limit")
	modelURL := firstNonEmpty(apikit.Setting(env, "model_usage_endpoint", "Z_AI_MODEL_USAGE_ENDPOINT"), base+"/api/monitor/usage/model-usage")
	// Endpoint overrides receive the API key: only z.ai / bigmodel.cn hosts (or loopback).
	for _, u := range []string{quotaURL, modelURL} {
		if err := safehttp.CheckVendorURL(u, zaiDomains...); err != nil {
			return fmt.Errorf("zai: %w", err)
		}
	}
	if scope == "team" {
		quotaURL = withQuery(quotaURL, "type", "2")
	}
	c := apikit.NewClient(env, "z.ai", headers)

	var q struct {
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Success bool   `json:"success"`
		Data    *struct {
			Limits      []limit `json:"limits"`
			PlanName    string  `json:"planName"`
			Plan        string  `json:"plan"`
			PlanType    string  `json:"plan_type"`
			PackageName string  `json:"packageName"`
			Level       string  `json:"level"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, quotaURL, nil, &q); err != nil {
		return err
	}
	if !q.Success || q.Code != 200 {
		return fmt.Errorf("zai: quota API error: %s", firstNonEmpty(q.Msg, "invalid response"))
	}
	if q.Data == nil || q.Data.Limits == nil {
		return fmt.Errorf("zai: unsupported quota format")
	}
	plan := firstNonEmpty(q.Data.PlanName, q.Data.Plan, q.Data.PlanType, q.Data.PackageName, q.Data.Level)
	r.SetKeyAccount(key, displayPlan(plan), core.BillingSubscription)

	now := r.Now()
	var tokenLimits []limit
	for _, l := range q.Data.Limits {
		switch l.Type {
		case "TOKENS_LIMIT", "CREDIT_LIMIT":
			tokenLimits = append(tokenLimits, l)
		case "TIME_LIMIT":
			var resets *time.Time
			if l.NextResetTime != nil {
				resets = apikit.TimePtr(time.UnixMilli(*l.NextResetTime))
			}
			if l.Usage != nil && *l.Usage > 0 {
				used := float64(*l.Usage) * l.percent() / 100
				r.Window("mcp_monthly", "MCP (monthly)", used, float64(*l.Usage), "requests", resets)
			} else {
				r.Percent("mcp_monthly", "MCP (monthly)", l.percent(), resets)
			}
		}
	}
	sort.SliceStable(tokenLimits, func(i, j int) bool {
		mi, mj := tokenLimits[i].minutes(), tokenLimits[j].minutes()
		if mi == 0 {
			mi = 1 << 30
		}
		if mj == 0 {
			mj = 1 << 30
		}
		return mi < mj
	})
	used := map[string]bool{}
	for _, l := range tokenLimits {
		mins := l.minutes()
		window := apikit.WindowName(mins)
		if window == "" || used[window] {
			window = fmt.Sprintf("quota_%d", len(used)+1)
		}
		used[window] = true
		var resets *time.Time
		if l.NextResetTime != nil {
			t := time.UnixMilli(*l.NextResetTime).UTC()
			// A five-hour reset cannot be more than five hours away; never guess a timezone fix.
			if mins != 300 || !t.After(now.Add(5*time.Hour+time.Minute)) {
				resets = &t
			}
		}
		label := apikit.WindowLabel(mins)
		if l.Type == "CREDIT_LIMIT" {
			label += " credits"
		} else {
			label += " tokens"
		}
		if l.Usage != nil && *l.Usage > 0 {
			unit := "tokens"
			if l.Type == "CREDIT_LIMIT" {
				unit = "credits"
			}
			r.Window(window, strings.TrimSpace(label), float64(*l.Usage)*l.percent()/100, float64(*l.Usage), unit, resets)
		} else {
			r.Percent(window, strings.TrimSpace(label), l.percent(), resets)
		}
	}

	if region == "bigmodel-cn" {
		balanceURL := firstNonEmpty(apikit.Setting(env, "balance_endpoint", "Z_AI_BALANCE_ENDPOINT", "Z_AI_BALANCE_URL"),
			"https://www.bigmodel.cn/api/biz/account/query-customer-account-report")
		var b struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := safehttp.CheckVendorURL(balanceURL, zaiDomains...); err != nil {
			return fmt.Errorf("zai: %w", err)
		}
		if err := c.GetJSON(ctx, balanceURL, nil, &b); err == nil && b.Success {
			v, ok := apikit.Num(b.Data["availableBalance"])
			if !ok {
				v, ok = apikit.Num(b.Data["balance"])
			}
			if ok {
				r.BalanceMoney("credits", "Account balance", v, "CNY")
			}
		}
	}

	// Hourly per-model token usage since yesterday 00:00 (local time, like CodexBar).
	if err := modelUsage(ctx, c, modelURL, scope == "team", r); err != nil {
		apikit.Logf(env, "zai: model usage unavailable: %v", err)
	}
	return nil
}

func modelUsage(ctx context.Context, c *apikit.Client, endpoint string, team bool, r *apikit.Result) error {
	loc := time.Local
	now := r.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	end := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 59, 59, 0, loc)
	const layout = "2006-01-02 15:04:05"
	u := strings.SplitN(endpoint, "?", 2)[0] + "?startTime=" + url.QueryEscape(start.Format(layout)) + "&endTime=" + url.QueryEscape(end.Format(layout))
	if team {
		u += "&type=3"
	}
	var resp struct {
		Code    int  `json:"code"`
		Success bool `json:"success"`
		Data    *struct {
			XTime         []string `json:"x_time"`
			ModelDataList []struct {
				ModelName   string `json:"modelName"`
				TokensUsage []any  `json:"tokensUsage"`
			} `json:"modelDataList"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, u, nil, &resp); err != nil {
		return err
	}
	if !resp.Success || resp.Code != 200 || resp.Data == nil {
		return fmt.Errorf("invalid model usage response")
	}
	for i, label := range resp.Data.XTime {
		t, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(label), loc)
		if err != nil {
			t, err = time.ParseInLocation("2006-01-02", strings.TrimSpace(label), loc)
			if err != nil {
				continue
			}
		}
		for _, m := range resp.Data.ModelDataList {
			if i >= len(m.TokensUsage) {
				continue
			}
			n, ok := apikit.Num(m.TokensUsage[i])
			if !ok || n <= 0 {
				continue
			}
			model := firstNonEmpty(strings.TrimSpace(m.ModelName), "unknown")
			// The API reports one unsplit token total per model and hour; book it as input.
			tok := core.Tokens{Input: int64(n)}
			r.Event(model, t, tok, 0, pricing.CostAt(id, model, t, tok), core.SourceProviderAPI)
		}
	}
	return nil
}

func displayPlan(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.ToLower(p) == p {
		return strings.ToUpper(p[:1]) + p[1:]
	}
	return p
}

// zaiDomains are the vendor hosts an endpoint override may point at.
var zaiDomains = []string{"z.ai", "bigmodel.cn"}

func withQuery(raw, k, v string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set(k, v)
	u.RawQuery = q.Encode()
	return u.String()
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
