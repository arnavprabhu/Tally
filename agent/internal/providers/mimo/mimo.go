// Package mimo ports CodexBar's Xiaomi MiMo provider (MiMoUsageFetcher.swift):
// account balance (/api/v1/balance) and token-plan monthly credits
// (/api/v1/tokenPlan/detail + /api/v1/tokenPlan/usage) from
// platform.xiaomimimo.com. MiMo has no API-key usage endpoint; the console
// Cookie header (needs api-platform_serviceToken + userId) is stored with
// `tally keys set mimo` (CodexBar's manual cookie mode).
package mimo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "mimo"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Xiaomi MiMo",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     nil, // CodexBar has no cookie env var for MiMo
			DefaultOn:   true,
			Description: "Xiaomi MiMo balance and token-plan credits (console session cookie)",
			Docs:        "tally keys set mimo with a Cookie header from platform.xiaomimimo.com (api-platform_serviceToken + userId)",
		},
		Fetch: fetch,
	})
}

const defaultAPIBase = "https://platform.xiaomimimo.com/api/v1"

// apiBase returns the API base; an override receives the console cookie, so it must
// stay on xiaomimimo.com over https (or be an exact loopback host).
func apiBase(env *core.Env) (string, error) {
	b := apikit.Setting(env, "api_url", "MIMO_API_URL")
	if b == "" {
		return defaultAPIBase, nil
	}
	if err := safehttp.CheckOverride(b, defaultAPIBase); err != nil {
		return "", fmt.Errorf("mimo: api_url: %w", err)
	}
	return strings.TrimRight(b, "/"), nil
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	cookie := apikit.NormalizeCookie(raw)
	userID := apikit.CookieValue(cookie, "userId")
	if apikit.CookieValue(cookie, "api-platform_serviceToken") == "" || userID == "" {
		return fmt.Errorf("mimo: cookie header must include api-platform_serviceToken and userId")
	}
	c := apikit.NewClient(env, "MiMo", map[string]string{
		"Accept":          "application/json, text/plain, */*",
		"Cookie":          cookie,
		"Accept-Language": "en-US,en;q=0.9",
		"x-timeZone":      "UTC+00:00",
		"Origin":          "https://platform.xiaomimimo.com",
		"Referer":         "https://platform.xiaomimimo.com/#/console/balance",
		"User-Agent":      apikit.BrowserUA,
	})
	base, err := apiBase(env)
	if err != nil {
		return err
	}
	get := func(path string, out any) error {
		resp, err := c.Do(ctx, apikit.Request{URL: base + path, NoRedirect: true})
		if err != nil {
			return err
		}
		switch {
		case resp.Status == 401 || (resp.Status >= 300 && resp.Status < 400):
			return fmt.Errorf("mimo: browser session expired — copy a fresh Cookie header")
		case resp.Status == 403:
			return fmt.Errorf("mimo: session cookie rejected")
		case !resp.OK():
			return &apikit.StatusError{Name: "MiMo", Status: resp.Status}
		}
		if err := resp.JSON(out); err != nil {
			return fmt.Errorf("mimo: invalid JSON")
		}
		return nil
	}
	var bal struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    *struct {
			Balance     string `json:"balance"`
			Currency    string `json:"currency"`
			CashBalance string `json:"cashBalance"`
			GiftBalance string `json:"giftBalance"`
		} `json:"data"`
	}
	if err := get("/balance", &bal); err != nil {
		return err
	}
	if bal.Code == 401 {
		return fmt.Errorf("mimo: login required")
	}
	if bal.Code != 0 || bal.Data == nil {
		return fmt.Errorf("mimo: %s", firstNonEmpty(bal.Message, fmt.Sprintf("code %d", bal.Code)))
	}
	amount, ok := apikit.ParseMoney(bal.Data.Balance)
	if !ok || strings.TrimSpace(bal.Data.Currency) == "" {
		return fmt.Errorf("mimo: invalid balance payload")
	}
	r.SetAccount(id+":user:"+userID, "", "", core.BillingAPI)
	label := "Balance"
	if gift, ok := apikit.ParseMoney(bal.Data.GiftBalance); ok && gift > 0 {
		cash, _ := apikit.ParseMoney(bal.Data.CashBalance)
		label = fmt.Sprintf("Balance (paid %s / granted %s)", apikit.Money(cash, bal.Data.Currency), apikit.Money(gift, bal.Data.Currency))
	}
	r.BalanceMoney("credits", label, amount, bal.Data.Currency)

	// Token plan (optional).
	var detail struct {
		Code int `json:"code"`
		Data *struct {
			PlanCode         string `json:"planCode"`
			CurrentPeriodEnd string `json:"currentPeriodEnd"`
			Expired          bool   `json:"expired"`
		} `json:"data"`
	}
	var periodEnd *time.Time
	if err := get("/tokenPlan/detail", &detail); err == nil && detail.Code == 0 && detail.Data != nil && !detail.Data.Expired {
		if detail.Data.PlanCode != "" {
			r.Account.PlanName = detail.Data.PlanCode
			r.Account.BillingMode = core.BillingSubscription
		}
		if t, err := time.Parse("2006-01-02 15:04:05", detail.Data.CurrentPeriodEnd); err == nil {
			periodEnd = &t
		}
	}
	var usage struct {
		Code int `json:"code"`
		Data *struct {
			MonthUsage *struct {
				Percent float64 `json:"percent"`
				Items   []struct {
					Name    string  `json:"name"`
					Used    float64 `json:"used"`
					Limit   float64 `json:"limit"`
					Percent float64 `json:"percent"`
				} `json:"items"`
			} `json:"monthUsage"`
		} `json:"data"`
	}
	if err := get("/tokenPlan/usage", &usage); err == nil && usage.Code == 0 && usage.Data != nil && usage.Data.MonthUsage != nil && len(usage.Data.MonthUsage.Items) > 0 {
		it := usage.Data.MonthUsage.Items[0]
		if it.Limit > 0 {
			r.Window("monthly", "Token plan credits", it.Used, it.Limit, "credits", periodEnd)
		}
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
