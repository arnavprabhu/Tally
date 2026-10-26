// Package qwencloud ports CodexBar's Qwen Cloud Team Token Plan plugin
// (Resources/Plugins/qwencloud-team.js): the team credit pool from the
// home.qwencloud.com console gateway (tool/user/info.json → sec_token,
// ea-service/LoadHumanInfo → billing selector, BssOpenAPI-V3/
// GetSeatSubscriptionSummary). Qwen Cloud has no API-key usage endpoint, so the
// console Cookie header is stored with `tally keys set qwencloud`
// (CodexBar's QWEN_CLOUD_COOKIE). The Individual Token Plan path (sfm_bailian
// gateway with cornerstone envelopes) is not ported yet.
package qwencloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "qwencloud"

var base = "https://home.qwencloud.com"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Qwen Cloud",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"QWEN_CLOUD_COOKIE"},
			DefaultOn:   true,
			Description: "Qwen Cloud Team Token Plan credit pool (console session cookie)",
			Docs:        "tally keys set qwencloud with a Cookie header copied from home.qwencloud.com/analytics/token-plan/team",
		},
		Fetch: fetch,
	})
}

var specRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	cookie := apikit.NormalizeCookie(raw)
	if cookie == "" {
		return fmt.Errorf("qwencloud: configured value is not a Cookie header")
	}
	c := apikit.NewClient(env, "Qwen Cloud", map[string]string{
		"Cookie":     cookie,
		"Referer":    base + "/analytics/token-plan/team",
		"User-Agent": apikit.BrowserUA,
	})
	decode := func(resp *apikit.Response, err error) (map[string]any, error) {
		if err != nil {
			return nil, err
		}
		switch {
		case resp.Status == 401 || resp.Status == 403:
			return nil, fmt.Errorf("qwencloud: session expired — copy a fresh Cookie header")
		case resp.Status == 429:
			return nil, fmt.Errorf("qwencloud: rate limited")
		case !resp.OK():
			return nil, &apikit.StatusError{Name: "Qwen Cloud", Status: resp.Status}
		}
		v, err := resp.Any()
		m := apikit.Obj(v)
		if err != nil || m == nil {
			return nil, fmt.Errorf("qwencloud: unsupported response")
		}
		switch apikit.Str(m["code"]) {
		case "ConsoleNeedLogin", "BailianGateway.Login.NotLogined", "NO_LOGIN":
			return nil, fmt.Errorf("qwencloud: login required — copy a fresh Cookie header")
		}
		return m, nil
	}
	info, err := decode(c.Do(ctx, apikit.Request{URL: base + "/tool/user/info.json"}))
	if err != nil {
		return err
	}
	token := apikit.Str(apikit.Path(info, "data", "secToken"))
	if token == "" {
		return fmt.Errorf("qwencloud: login required (no sec_token)")
	}
	rpc := func(product, action string, params map[string]any, region string) (map[string]any, error) {
		pj, _ := json.Marshal(params)
		form := url.Values{"product": {product}, "action": {action}, "sec_token": {token}, "region": {region}, "params": {string(pj)}}
		if action == "GetSeatSubscriptionSummary" {
			form.Set("language", "zh-CN")
		}
		u := fmt.Sprintf("%s/data/api.json?product=%s&action=%s", base, url.QueryEscape(product), url.QueryEscape(action))
		root, err := decode(c.Do(ctx, apikit.Request{Method: "POST", URL: u, Body: form, Headers: map[string]string{"Origin": base}}))
		if err != nil {
			return nil, err
		}
		res := apikit.Obj(root["data"])
		if ok, has := root["successResponse"].(bool); has && !ok {
			return nil, fmt.Errorf("qwencloud: %s failed", action)
		}
		if res != nil {
			if ok, has := res["Success"].(bool); has && !ok {
				return nil, fmt.Errorf("qwencloud: %s failed", action)
			}
		}
		if succ, _ := root["successResponse"].(bool); (!succ && apikit.Str(root["code"]) != "200") || res == nil {
			return nil, fmt.Errorf("qwencloud: unsupported gateway envelope")
		}
		return res, nil
	}
	human, err := rpc("ea-service", "LoadHumanInfo", map[string]any{}, "ap-southeast-1")
	if err != nil {
		return err
	}
	params := map[string]any{"productCode": "sfm_tokenplanteams_dp_intl"}
	if nbid := apikit.Str(apikit.Path(human, "Data", "SellerInfoDto", "Nbid")); nbid != "" {
		params["Nbid"] = nbid
	}
	summary, err := rpc("BssOpenAPI-V3", "GetSeatSubscriptionSummary", params, "cn-hangzhou")
	if err != nil {
		return err
	}
	r.SetAccount("", "Qwen Cloud (web session)", "", core.BillingSubscription)
	data := apikit.Obj(summary["Data"])
	if data == nil || len(data) == 0 {
		apikit.Logf(env, "qwencloud: no active Team subscription")
		return nil
	}
	groups := apikit.Arr(data["SubscriptionGroupList"])
	if len(groups) == 0 {
		return nil
	}
	start, _ := apikit.Num(data["StartTime"])
	end, _ := apikit.Num(data["EndTime"])
	now := float64(r.Now().UnixMilli())
	if start <= 0 || end <= start {
		return fmt.Errorf("qwencloud: unsupported subscription period")
	}
	if now < start || now >= end {
		return nil
	}
	if apikit.Str(data["ProductCode"]) != "sfm_tokenplanteams_dp_intl" {
		return fmt.Errorf("qwencloud: unsupported subscription product")
	}
	if len(groups) != 1 {
		return fmt.Errorf("qwencloud: multiple credit pools are not supported")
	}
	group := apikit.Obj(groups[0])
	var equity map[string]any
	n := 0
	for _, e := range apikit.Arr(group["EquityList"]) {
		if m := apikit.Obj(e); apikit.Str(m["EquityCode"]) == "credit_value" {
			equity, n = m, n+1
		}
	}
	if n != 1 {
		return fmt.Errorf("qwencloud: unsupported credit equity")
	}
	total, ok1 := apikit.Num(equity["TotalValue"])
	remaining, ok2 := apikit.Num(equity["SurplusValue"])
	if !ok1 || !ok2 || total <= 0 || remaining > total {
		return fmt.Errorf("qwencloud: unsupported credit count")
	}
	var resets *time.Time
	if ms, ok := apikit.Num(group["NextCycleFlushTime"]); ok && ms > 0 {
		resets = apikit.TimePtr(time.UnixMilli(int64(ms)))
	}
	plan := "Team Token Plan"
	if s := apikit.Str(group["SpecType"]); specRe.MatchString(s) {
		plan = strings.ToUpper(s[:1]) + s[1:] + " Team"
	}
	r.Account.PlanName = plan
	r.Window("team_credits", "Team credits", total-remaining, total, "credits", resets)
	return nil
}
