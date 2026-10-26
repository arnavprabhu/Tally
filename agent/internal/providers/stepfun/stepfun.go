// Package stepfun ports CodexBar's StepFun provider (manual-token mode): Step Plan
// 5-hour / weekly rate windows (Coding Plan) or the credit pool (Token Plan) from
// platform.stepfun.com …/Dashboard/QueryStepPlanRateLimit, plus the plan name from
// GetStepPlanStatus. Authentication is the console Oasis-Token
// (`tally keys set stepfun` / STEPFUN_TOKEN). CodexBar's username+password login
// flow is intentionally not ported (Tally does not store account passwords).
package stepfun

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const (
	id           = "stepfun"
	defaultWebID = "c8a1002d2c457e758785a9979832217c7c0b884c"
)

var (
	rateLimitURL  = "https://platform.stepfun.com/api/step.openapi.devcenter.Dashboard/QueryStepPlanRateLimit"
	planStatusURL = "https://platform.stepfun.com/api/step.openapi.devcenter.Dashboard/GetStepPlanStatus"
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "StepFun",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"STEPFUN_TOKEN"},
			DefaultOn:   true,
			Description: "StepFun Step Plan 5-hour / weekly windows or credit pool (console Oasis-Token)",
			Docs:        "tally keys set stepfun with the Oasis-Token cookie value from platform.stepfun.com",
		},
		Fetch: fetch,
	})
}

// webID derives the Oasis-Webid from the token's device_id claim (refresh half first).
func webID(token string) string {
	halves := strings.Split(token, "...")
	for i := len(halves) - 1; i >= 0; i-- {
		if c := apikit.JWTClaims(halves[i]); c != nil {
			if d := apikit.Str(c["device_id"]); d != "" {
				return d
			}
		}
	}
	return defaultWebID
}

type flex = json.RawMessage

func num(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return 0, false
	}
	return apikit.Num(v)
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	token, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	if v := apikit.CookieValue(apikit.NormalizeCookie(token), "Oasis-Token"); v != "" {
		token = v
	}
	wid := webID(token)
	c := apikit.NewClient(env, "StepFun", map[string]string{
		"oasis-appid":    "10300",
		"oasis-platform": "web",
		"oasis-webid":    wid,
		"User-Agent":     apikit.BrowserUA,
		"Cookie":         "Oasis-Token=" + token + "; Oasis-Webid=" + wid,
	})
	var resp struct {
		Status                 *int   `json:"status"`
		Code                   *int   `json:"code"`
		Message                string `json:"message"`
		Desc                   string `json:"desc"`
		FiveHourUsageLeftRate  flex   `json:"five_hour_usage_left_rate"`
		WeeklyUsageLeftRate    flex   `json:"weekly_usage_left_rate"`
		FiveHourUsageResetTime flex   `json:"five_hour_usage_reset_time"`
		WeeklyUsageResetTime   flex   `json:"weekly_usage_reset_time"`
		PlanFamily             flex   `json:"plan_family"`
		PlanCreditRateLimit    *struct {
			SubscriptionCreditLeftRate  flex `json:"subscription_credit_left_rate"`
			SubscriptionCreditResetTime flex `json:"subscription_credit_reset_time"`
			TopupCreditLeftRate         flex `json:"topup_credit_left_rate"`
			CreditBuckets               []struct {
				CreditTotal    flex `json:"credit_total"`
				CreditResidual flex `json:"credit_residual"`
			} `json:"credit_buckets"`
		} `json:"plan_credit_rate_limit"`
	}
	if err := c.PostJSON(ctx, rateLimitURL, []byte("{}"), map[string]string{"Content-Type": "application/json"}, &resp); err != nil {
		if apikit.IsStatus(err, 401, 403) {
			return fmt.Errorf("stepfun: Oasis-Token rejected — copy a fresh token")
		}
		return err
	}
	if resp.Status == nil || *resp.Status != 1 {
		msg := firstNonEmpty(resp.Message, resp.Desc)
		if msg == "" && resp.Code != nil {
			msg = fmt.Sprintf("code %d", *resp.Code)
		}
		return fmt.Errorf("stepfun: %s", firstNonEmpty(msg, "unknown error"))
	}
	fiveReset, _ := num(resp.FiveHourUsageResetTime)
	weekReset, _ := num(resp.WeeklyUsageResetTime)
	cr := resp.PlanCreditRateLimit
	hasLiveWindow := fiveReset > 0 || weekReset > 0
	hasCreditPool := false
	if cr != nil {
		_, a := num(cr.SubscriptionCreditLeftRate)
		_, b := num(cr.TopupCreditLeftRate)
		hasCreditPool = a || b || len(cr.CreditBuckets) > 0
	}
	family, _ := num(resp.PlanFamily)
	isCredit := !hasLiveWindow && (hasCreditPool || family == 2)

	plan := ""
	var status struct {
		Subscription *struct {
			Name string `json:"name"`
		} `json:"subscription"`
	}
	if err := c.PostJSON(ctx, planStatusURL, []byte("{}"), map[string]string{"Content-Type": "application/json"}, &status); err == nil && status.Subscription != nil {
		plan = strings.TrimSpace(status.Subscription.Name)
	}
	accountID := token
	if c := apikit.JWTClaims(strings.Split(token, "...")[0]); c != nil {
		if u := firstNonEmpty(apikit.Str(c["user_id"]), apikit.Str(c["uid"]), apikit.Str(c["sub"])); u != "" {
			accountID = "user:" + u
		}
	}
	if accountID == token {
		r.SetKeyAccount(token, plan, core.BillingSubscription)
	} else {
		r.SetAccount(id+":"+accountID, "", plan, core.BillingSubscription)
	}

	if isCredit {
		if cr == nil {
			return nil // credit plan without balance data yet
		}
		left, ok := creditLeft(cr.CreditBuckets, cr.SubscriptionCreditLeftRate, cr.TopupCreditLeftRate)
		if !ok {
			return nil
		}
		var resets *time.Time
		if t, ok := num(cr.SubscriptionCreditResetTime); ok && t > 0 {
			resets = apikit.TimePtr(apikit.UnixTime(t))
		}
		r.Percent("credits", "Plan credits", (1-left)*100, resets)
		return nil
	}
	fiveLeft, ok1 := num(resp.FiveHourUsageLeftRate)
	weekLeft, ok2 := num(resp.WeeklyUsageLeftRate)
	if !ok1 || !ok2 {
		return fmt.Errorf("stepfun: missing usage rate fields")
	}
	reset := func(v float64) *time.Time {
		if v <= 0 {
			return nil
		}
		return apikit.TimePtr(apikit.UnixTime(v))
	}
	r.Percent("session", "5-hour", (1-fiveLeft)*100, reset(fiveReset))
	r.Percent("weekly", "Weekly", (1-weekLeft)*100, reset(weekReset))
	return nil
}

func creditLeft(buckets []struct {
	CreditTotal    flex `json:"credit_total"`
	CreditResidual flex `json:"credit_residual"`
}, sub, topup flex) (float64, bool) {
	if len(buckets) > 0 {
		var total, residual float64
		valid := true
		for _, b := range buckets {
			t, ok1 := num(b.CreditTotal)
			rv, ok2 := num(b.CreditResidual)
			if !ok1 || !ok2 || t <= 0 || rv < 0 || rv > t {
				valid = false
				break
			}
			total += t
			residual += rv
		}
		if valid && total > 0 {
			return residual / total, true
		}
	}
	if v, ok := num(sub); ok {
		return v, true
	}
	return num(topup)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
