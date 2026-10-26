// Package deepseek ports CodexBar's DeepSeek provider: API-key balance
// (api.deepseek.com/user/balance) and, with an optional DeepSeek Platform session
// token, per-model daily tokens + cost from the Platform usage endpoints
// (platform.deepseek.com/api/v0/usage/by_api_key/{amount,cost}).
package deepseek

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "deepseek"

var (
	balanceURL  = "https://api.deepseek.com/user/balance"
	amountURL   = "https://platform.deepseek.com/api/v0/usage/by_api_key/amount"
	costURL     = "https://platform.deepseek.com/api/v0/usage/by_api_key/cost"
	platformEnv = []string{"DEEPSEEK_PLATFORM_TOKEN", "DEEPSEEK_USER_TOKEN"}
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "DeepSeek",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"DEEPSEEK_API_KEY", "DEEPSEEK_KEY"},
			DefaultOn:   true,
			Description: "DeepSeek balance; per-model daily tokens/cost with an optional Platform session token",
			Docs:        "tally keys set deepseek; optional DEEPSEEK_PLATFORM_TOKEN (platform.deepseek.com localStorage userToken) for usage history",
		},
		DetectFn: func(env *core.Env) bool {
			return apikit.Key(env) != "" || apikit.Setting(env, "platform_token", platformEnv...) != ""
		},
		Fetch: fetch,
	})
}

type balanceInfo struct {
	Currency        string `json:"currency"`
	TotalBalance    string `json:"total_balance"`
	GrantedBalance  string `json:"granted_balance"`
	ToppedUpBalance string `json:"topped_up_balance"`
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key := apikit.Key(env)
	platform := apikit.Setting(env, "platform_token", platformEnv...)
	if key == "" && platform == "" {
		return fmt.Errorf("deepseek: no credential configured — run `tally keys set deepseek`")
	}
	if key != "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
	} else {
		r.SetAccount(id+":platform", "DeepSeek Platform", "", core.BillingAPI)
	}
	var errs []string
	if key != "" {
		if err := fetchBalance(ctx, env, key, r); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if platform != "" {
		if err := fetchUsage(ctx, env, platform, r); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 && (len(r.Limits()) == 0 && r.EventCount() == 0) {
		return fmt.Errorf("deepseek: %s", strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		apikit.Logf(env, "deepseek: partial: %s", strings.Join(errs, "; "))
	}
	return nil
}

func fetchBalance(ctx context.Context, env *core.Env, key string, r *apikit.Result) error {
	c := apikit.NewClient(env, "DeepSeek", apikit.Bearer(key))
	var resp struct {
		IsAvailable  bool          `json:"is_available"`
		BalanceInfos []balanceInfo `json:"balance_infos"`
	}
	if err := c.GetJSON(ctx, balanceURL, nil, &resp); err != nil {
		return err
	}
	if len(resp.BalanceInfos) == 0 {
		return fmt.Errorf("DeepSeek: balance response had no balance_infos")
	}
	info := resp.BalanceInfos[0]
	for _, b := range resp.BalanceInfos { // prefer USD
		if strings.EqualFold(b.Currency, "USD") {
			info = b
		}
	}
	total, _ := apikit.ParseMoney(info.TotalBalance)
	label := "Balance"
	if g, ok := apikit.ParseMoney(info.GrantedBalance); ok && g > 0 {
		p, _ := apikit.ParseMoney(info.ToppedUpBalance)
		label = fmt.Sprintf("Balance (paid %s / granted %s)", apikit.Money(p, info.Currency), apikit.Money(g, info.Currency))
	}
	if !resp.IsAvailable && total > 0 {
		label += " — unavailable for API calls"
	}
	r.BalanceMoney("credits", label, total, info.Currency)
	return nil
}

// fetchUsage reads the Platform per-key daily buckets for the last 30 UTC days.
func fetchUsage(ctx context.Context, env *core.Env, token string, r *apikit.Result) error {
	c := apikit.NewClient(env, "DeepSeek Platform", map[string]string{
		"Authorization":     "Bearer " + token,
		"x-client-platform": "web",
	})
	now := r.Now()
	start := apikit.DayStart(now).AddDate(0, 0, -29)
	if s := apikit.DayStart(r.Since()); s.After(start) {
		start = s
	}
	end := apikit.DayStart(now).AddDate(0, 0, 1)
	q := url.Values{}
	q.Set("start", strconv.FormatInt(start.Unix(), 10))
	q.Set("end", strconv.FormatInt(end.Unix(), 10))
	q.Set("tz", "0") // UTC day buckets
	amountResp, err := c.Get(ctx, amountURL+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	amount, err := amountResp.Any()
	if err != nil {
		return fmt.Errorf("DeepSeek Platform: invalid usage JSON")
	}
	if err := platformErr(amount); err != nil {
		return err
	}
	type dayModel struct {
		day   time.Time
		model string
	}
	tokens := map[dayModel]core.Tokens{}
	reqs := map[dayModel]int{}
	costs := map[dayModel]float64{}
	for _, s := range apikit.Arr(apikit.Path(amount, "data", "biz_data", "series")) {
		so := apikit.Obj(s)
		model := apikit.Str(so["model"])
		for _, b := range apikit.Arr(so["buckets"]) {
			bo := apikit.Obj(b)
			t, ok := apikit.Num(bo["time"])
			if !ok {
				continue
			}
			k := dayModel{apikit.DayStart(apikit.UnixTime(t)), model}
			u := apikit.Obj(bo["usage"])
			tk := tokens[k]
			tk.CacheRead += apikit.I(u["PROMPT_CACHE_HIT_TOKEN"])
			tk.Input += apikit.I(u["PROMPT_CACHE_MISS_TOKEN"])
			tk.Output += apikit.I(u["RESPONSE_TOKEN"])
			tokens[k] = tk
			reqs[k] += int(apikit.I(u["REQUEST"]))
		}
	}
	// Cost is optional; a failure keeps the token counts (cost then falls back to list price).
	costOK := false
	if costResp, err := c.Get(ctx, costURL+"?"+q.Encode(), nil); err == nil {
		if cv, err := costResp.Any(); err == nil && platformErr(cv) == nil {
			currencies := apikit.Arr(apikit.Path(cv, "data", "biz_data", "data"))
			pick := pickCurrency(currencies)
			if pick != nil {
				costOK = true
				cur := apikit.Str(pick["currency"])
				for _, s := range apikit.Arr(pick["series"]) {
					so := apikit.Obj(s)
					model := apikit.Str(so["model"])
					for _, b := range apikit.Arr(so["buckets"]) {
						bo := apikit.Obj(b)
						t, ok := apikit.Num(bo["time"])
						if !ok {
							continue
						}
						amt, ok := apikit.Num(bo["cost"])
						if !ok {
							continue
						}
						usd, ok := apikit.ToUSD(amt, cur)
						if !ok {
							continue
						}
						costs[dayModel{apikit.DayStart(apikit.UnixTime(t)), model}] += usd
					}
				}
			}
		}
	}
	keys := map[dayModel]bool{}
	for k := range tokens {
		keys[k] = true
	}
	for k := range costs {
		keys[k] = true
	}
	for k := range keys {
		if k.day.Before(start) {
			continue
		}
		tk := tokens[k]
		cost := costs[k]
		src := core.SourceBillingAPI
		if !costOK {
			src = core.SourceProviderAPI
			cost = pricingCost(k.model, tk)
		}
		if tk.Total() == 0 && reqs[k] == 0 && cost == 0 {
			continue
		}
		r.Event(k.model, k.day, tk, reqs[k], cost, src)
	}
	return nil
}

// pickCurrency prefers USD, else the first currency entry with series.
func pickCurrency(list []any) map[string]any {
	var first map[string]any
	for _, e := range list {
		o := apikit.Obj(e)
		if o == nil {
			continue
		}
		if first == nil {
			first = o
		}
		if strings.EqualFold(apikit.Str(o["currency"]), "USD") {
			return o
		}
	}
	return first
}

// platformErr maps DeepSeek's envelope codes (40002/40003 = expired session).
func platformErr(v any) error {
	code := apikit.I(apikit.Path(v, "code"))
	biz := apikit.I(apikit.Path(v, "data", "biz_code"))
	for _, c := range []int64{code, biz} {
		if c == 40002 || c == 40003 {
			return fmt.Errorf("DeepSeek Platform session expired — copy a fresh userToken")
		}
		if c != 0 {
			return fmt.Errorf("DeepSeek Platform error code %d", c)
		}
	}
	return nil
}

func pricingCost(model string, t core.Tokens) float64 { return pricing.Cost(id, model, t) }
