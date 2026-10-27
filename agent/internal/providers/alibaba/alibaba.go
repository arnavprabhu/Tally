// Package alibaba ports CodexBar's Alibaba Coding Plan provider (API-key mode):
// 5-hour / weekly / monthly quota from the Model Studio (international) or
// Bailian (China mainland) console gateway
// POST /data/api.json?action=zeldaEasy.broadscope-bailian.codingPlan.queryCodingPlanInstanceInfoV2.
// International is retried on the China host when it rejects the key. Some China
// accounts only answer with ConsoleNeedLogin in API-key mode (a known CodexBar
// limitation); that is surfaced as an explicit error.
package alibaba

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "alibaba"

type region struct {
	gateway, dashboard, commodity, regionID string
}

var regions = map[string]region{
	"intl": {"https://modelstudio.console.alibabacloud.com", "https://modelstudio.console.alibabacloud.com/ap-southeast-1/?tab=coding-plan#/efm/coding_plan", "sfm_codingplan_public_intl", "ap-southeast-1"},
	"cn":   {"https://bailian.console.aliyun.com", "https://bailian.console.aliyun.com/cn-beijing/?tab=model#/efm/coding_plan", "sfm_codingplan_public_cn", "cn-beijing"},
}

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Alibaba Coding Plan",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"ALIBABA_CODING_PLAN_API_KEY", "ALIBABA_QWEN_API_KEY", "DASHSCOPE_API_KEY"},
			DefaultOn:   true,
			Description: "Alibaba Model Studio / Bailian Coding Plan 5-hour, weekly and monthly quota",
			Docs:        "tally keys set alibaba (Coding Plan / DashScope key); region option = intl (default) | cn",
		},
		Fetch: fetch,
	})
}

func (rg region) quotaURL() string {
	q := url.Values{}
	q.Set("action", "zeldaEasy.broadscope-bailian.codingPlan.queryCodingPlanInstanceInfoV2")
	q.Set("product", "broadscope-bailian")
	q.Set("api", "queryCodingPlanInstanceInfoV2")
	q.Set("currentRegionId", rg.regionID)
	return rg.gateway + "/data/api.json?" + q.Encode()
}

type fetchErr struct {
	msg   string
	retry bool // worth retrying on the alternate region
}

func (e *fetchErr) Error() string { return "alibaba: " + e.msg }

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	reg := strings.ToLower(apikit.Setting(env, "region", "ALIBABA_CODING_PLAN_REGION"))
	if reg != "cn" {
		reg = "intl"
	}
	override := apikit.Setting(env, "quota_url", "ALIBABA_CODING_PLAN_QUOTA_URL")
	// The override receives the API key: only the console hosts' domains (or loopback).
	if override != "" {
		if err := safehttp.CheckVendorURL(override, "alibabacloud.com", "aliyun.com"); err != nil {
			return fmt.Errorf("alibaba: quota URL override: %w", err)
		}
	}
	c := apikit.NewClient(env, "Alibaba Coding Plan", map[string]string{
		"Authorization":       "Bearer " + key,
		"x-api-key":           key,
		"X-DashScope-API-Key": key,
		"User-Agent":          apikit.BrowserUA,
	})
	v, err := query(ctx, c, regions[reg], override)
	if fe, ok := err.(*fetchErr); ok && fe.retry && reg == "intl" && override == "" {
		v, err = query(ctx, c, regions["cn"], "")
	}
	if err != nil {
		return err
	}
	return parse(v, key, r)
}

func query(ctx context.Context, c *apikit.Client, rg region, override string) (map[string]any, error) {
	u := rg.quotaURL()
	if override != "" {
		u = override
	}
	body := map[string]any{"queryCodingPlanInstanceInfoRequest": map[string]any{"commodityCode": rg.commodity}}
	resp, err := c.Do(ctx, apikit.Request{Method: "POST", URL: u, Body: body, Headers: map[string]string{
		"Origin": rg.gateway, "Referer": rg.dashboard,
	}})
	if err != nil {
		return nil, err
	}
	if resp.Status == 401 || resp.Status == 403 {
		return nil, &fetchErr{msg: "API key rejected", retry: true}
	}
	if !resp.OK() {
		return nil, &fetchErr{msg: fmt.Sprintf("HTTP %d", resp.Status), retry: resp.Status == 404}
	}
	raw, err := resp.Any()
	if err != nil {
		return nil, &fetchErr{msg: "invalid JSON response"}
	}
	m := apikit.Obj(apikit.ExpandEmbeddedJSON(raw))
	if m == nil {
		return nil, &fetchErr{msg: "unexpected payload"}
	}
	if code, ok := apikit.Num(apikit.FindKey(m, apikit.IsNum, "statusCode", "status_code", "code")); ok && code != 0 && code != 200 {
		msg := apikit.Str(apikit.FindKey(m, apikit.IsStr, "statusMessage", "status_msg", "message", "msg"))
		l := strings.ToLower(msg)
		if code == 401 || code == 403 || strings.Contains(l, "api key") || strings.Contains(l, "unauthorized") {
			return nil, &fetchErr{msg: "API key rejected", retry: true}
		}
		return nil, &fetchErr{msg: firstNonEmpty(msg, fmt.Sprintf("status code %v", code))}
	}
	codeText := strings.ToLower(apikit.Str(apikit.FindKey(m, apikit.IsStr, "code", "status", "statusCode")))
	msgText := strings.ToLower(apikit.Str(apikit.FindKey(m, apikit.IsStr, "message", "msg", "statusMessage")))
	if strings.Contains(codeText, "login") || strings.Contains(msgText, "log in") || strings.Contains(msgText, "login") {
		return nil, &fetchErr{msg: "this region's coding-plan endpoint requires a console session (ConsoleNeedLogin); API-key mode is unavailable for this account", retry: true}
	}
	return m, nil
}

var instanceKeys = []string{"codingPlanInstanceInfos", "coding_plan_instance_infos"}

func activeScore(m map[string]any, now time.Time) int {
	if st := strings.ToUpper(apikit.FirstStr(m, "status", "instanceStatus")); st != "" {
		switch st {
		case "VALID", "ACTIVE":
			return 3
		case "EXPIRED", "INVALID", "INACTIVE", "DISABLED", "TERMINATED", "STOPPED":
			return -1
		}
	}
	if b, ok := apikit.Bool(apikit.First(m, "isActive", "active")); ok {
		if b {
			return 3
		}
		return -1
	}
	for _, k := range []string{"endTime", "periodEndTime", "expireTime", "expirationTime"} {
		if t := apikit.AnyTime(m[k]); t != nil && t.After(now) {
			return 1
		}
	}
	return 0
}

func parse(m map[string]any, key string, r *apikit.Result) error {
	now := r.Now()
	infos := apikit.Arr(apikit.FindKey(m, apikit.IsArr, instanceKeys...))
	var best map[string]any
	bestScore := -1 << 30
	for _, it := range infos {
		o := apikit.Obj(it)
		if o == nil {
			continue
		}
		if s := activeScore(o, now); s > bestScore {
			best, bestScore = o, s
		}
	}
	var quota map[string]any
	if best != nil {
		quota = apikit.Obj(apikit.FindKey(best, apikit.IsObj, "codingPlanQuotaInfo", "coding_plan_quota_info"))
		if quota == nil {
			quota = apikit.FindObjWithAny(best, "per5HourUsedQuota", "per5HourTotalQuota", "perWeekTotalQuota", "perBillMonthTotalQuota")
		}
	}
	if quota == nil && (len(infos) <= 1 || bestScore <= 0) {
		quota = apikit.Obj(apikit.FindKey(m, apikit.IsObj, "codingPlanQuotaInfo", "coding_plan_quota_info"))
		if quota == nil {
			quota = apikit.FindObjWithAny(m, "per5HourUsedQuota", "per5HourTotalQuota", "perWeekUsedQuota", "perWeekTotalQuota", "perBillMonthUsedQuota", "perBillMonthTotalQuota")
		}
	}
	plan := ""
	for _, src := range []map[string]any{best, m} {
		if src == nil {
			continue
		}
		for _, it := range apikit.Arr(apikit.FindKey(src, apikit.IsArr, instanceKeys...)) {
			if o := apikit.Obj(it); o != nil {
				if plan = apikit.FirstStr(o, "planName", "plan_name", "instanceName", "instance_name", "packageName", "package_name"); plan != "" {
					break
				}
			}
		}
		if plan == "" {
			plan = apikit.FirstStr(src, "planName", "plan_name", "instanceName", "packageName", "package_name")
		}
		if plan != "" {
			break
		}
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)
	n := 0
	if quota != nil {
		for _, w := range []struct {
			window, label string
			used, total   []string
			reset         []string
		}{
			{"session", "5-hour", []string{"per5HourUsedQuota", "perFiveHourUsedQuota"}, []string{"per5HourTotalQuota", "perFiveHourTotalQuota"}, []string{"per5HourQuotaNextRefreshTime", "perFiveHourQuotaNextRefreshTime"}},
			{"weekly", "Weekly", []string{"perWeekUsedQuota"}, []string{"perWeekTotalQuota"}, []string{"perWeekQuotaNextRefreshTime"}},
			{"monthly", "Monthly", []string{"perBillMonthUsedQuota", "perMonthUsedQuota"}, []string{"perBillMonthTotalQuota", "perMonthTotalQuota"}, []string{"perBillMonthQuotaNextRefreshTime", "perMonthQuotaNextRefreshTime"}},
		} {
			total, ok := apikit.FirstNum(quota, w.total...)
			if !ok || total <= 0 {
				continue
			}
			used, _ := apikit.FirstNum(quota, w.used...)
			r.Window(w.window, w.label, used, total, "requests", apikit.AnyTime(apikit.First(quota, w.reset...)))
			n++
		}
	}
	if n == 0 {
		src := best
		if src == nil {
			src = m
		}
		if plan != "" && activeScore(src, now) > 0 {
			return nil // plan visible and active, but no defensible quota counters
		}
		return fmt.Errorf("alibaba: no coding plan quota windows in response")
	}
	return nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
