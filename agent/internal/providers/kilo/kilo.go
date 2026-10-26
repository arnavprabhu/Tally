// Package kilo implements the "kilo" provider: Kilo CLI (an OpenCode fork) token usage from
// ~/.local/share/kilo/kilo.db plus Kilo credits / Kilo Pass state from app.kilo.ai using the
// CLI's own login (~/.local/share/kilo/auth.json `kilo.access`) or KILO_API_KEY.
package kilo

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "kilo"

var apiBase = "https://app.kilo.ai/api/trpc"

var procedures = []string{"user.getCreditBlocks", "kiloPass.getState", "user.getAutoTopUpPaymentMethod"}

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Kilo",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth, core.KindAPIKey},
		EnvKeys:     []string{"KILO_API_KEY"},
		DefaultOn:   true,
		Description: "Kilo CLI token usage + recorded cost, Kilo credits and Kilo Pass",
		Docs:        "Reads ~/.local/share/kilo/kilo.db; credits via the Kilo CLI login (~/.local/share/kilo/auth.json) or KILO_API_KEY",
	}
}

func dbPath(env *core.Env) string {
	if p := strings.TrimSpace(env.Options["db_path"]); p != "" {
		return kit.ExpandHome(env.Home, p)
	}
	return kit.OpenCodeDBPath(env.Home, "kilo", "KILO_DB")
}

func authPath(env *core.Env) string {
	return filepath.Join(kit.DataHome(env.Home), "kilo", "auth.json")
}

func (provider) Detect(env *core.Env) bool {
	return env.APIKey() != "" || kit.AnyExists(dbPath(env), authPath(env))
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error
	rows, err := kit.ScanOpenCodeDB(ctx, dbPath(env))
	if err != nil {
		errs = append(errs, err)
	}
	res.Events = kit.FilterSince(env, kit.OpenCodeEvents(id, rows, nil))

	token, explicit := resolveToken(ctx, env)
	if token != "" {
		acct, limits, err := fetchUsage(ctx, env, apiBase, token)
		if err != nil {
			errs = append(errs, err)
		} else {
			res.Accounts = append(res.Accounts, acct)
			res.Limits = append(res.Limits, limits...)
		}
	} else if explicit {
		errs = append(errs, errors.New("kilo: no credentials"))
	}
	return res, errors.Join(errs...)
}

func resolveToken(ctx context.Context, env *core.Env) (string, bool) {
	if k := strings.TrimSpace(env.APIKey()); k != "" {
		return k, true
	}
	var auth struct {
		Kilo *struct {
			Access string `json:"access"`
			Key    string `json:"key"`
		} `json:"kilo"`
	}
	if kit.ReadJSON(authPath(env), &auth) == nil && auth.Kilo != nil {
		if t := strings.TrimSpace(auth.Kilo.Access); t != "" {
			return t, false
		}
		if t := strings.TrimSpace(auth.Kilo.Key); t != "" {
			return t, false
		}
	}
	if creds, ok := kit.ReadOpenCodeCredentials(ctx, dbPath(env), "kilo", "kilocode"); ok {
		for _, c := range creds {
			if t := c.Token(env.Now); t != "" {
				return t, false
			}
		}
	}
	return "", false
}

func batchURL(base string) string {
	input := map[string]any{}
	for i := range procedures {
		input[itoa(i)] = map[string]any{"json": nil}
	}
	data, _ := json.Marshal(input)
	q := url.Values{"batch": {"1"}, "input": {string(data)}}
	return strings.TrimRight(base, "/") + "/" + strings.Join(procedures, ",") + "?" + q.Encode()
}

func itoa(i int) string { return string(rune('0' + i)) }

func fetchUsage(ctx context.Context, env *core.Env, base, token string) (core.Account, []core.Limit, error) {
	headers := map[string]string{"Authorization": "Bearer " + token}
	if org := strings.TrimSpace(env.Options["organization_id"]); org != "" {
		headers["X-KILOCODE-ORGANIZATIONID"] = org
	}
	var root any
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", batchURL(base), headers, nil, &root); err != nil {
		if kit.IsAuthError(err) {
			return core.Account{}, nil, errors.New("kilo: unauthorized — run `kilo auth login` or update KILO_API_KEY")
		}
		return core.Account{}, nil, errors.New("kilo: usage: " + err.Error())
	}
	return parseBatch(root, env.Now)
}

func entries(root any) map[int]map[string]any {
	out := map[int]map[string]any{}
	switch r := root.(type) {
	case []any:
		for i, e := range r {
			if m := kit.Map(e); m != nil && i < len(procedures) {
				out[i] = m
			}
		}
	case map[string]any:
		if r["result"] != nil || r["error"] != nil {
			out[0] = r
			break
		}
		for k, v := range r {
			if len(k) == 1 && k[0] >= '0' && int(k[0]-'0') < len(procedures) {
				if m := kit.Map(v); m != nil {
					out[int(k[0]-'0')] = m
				}
			}
		}
	}
	return out
}

func payload(entry map[string]any) any {
	result := kit.Map(entry["result"])
	if result == nil {
		return nil
	}
	if data := kit.Map(result["data"]); data != nil {
		if j, ok := data["json"]; ok {
			return j
		}
		return data
	}
	return result["json"]
}

func trpcAuthError(entry map[string]any) bool {
	e := kit.Map(entry["error"])
	if e == nil {
		return false
	}
	b, _ := json.Marshal(e)
	s := strings.ToLower(string(b))
	return strings.Contains(s, "unauthorized") || strings.Contains(s, "forbidden")
}

func parseBatch(root any, now time.Time) (core.Account, []core.Limit, error) {
	es := entries(root)
	if len(es) == 0 {
		return core.Account{}, nil, errors.New("kilo: unexpected tRPC response")
	}
	for i := 0; i < 2; i++ {
		if e := es[i]; e != nil && trpcAuthError(e) {
			return core.Account{}, nil, errors.New("kilo: unauthorized — run `kilo auth login` or update KILO_API_KEY")
		}
	}
	acct := core.Account{Provider: id, BillingMode: core.BillingAPI}
	var limits []core.Limit

	if credits := kit.Map(payload(es[0])); credits != nil {
		if blocks, ok := credits["creditBlocks"].([]any); ok {
			var total, remaining float64
			var sawT, sawR bool
			for _, b := range blocks {
				bm := kit.Map(b)
				if v, ok := kit.Float(bm["amount_mUsd"]); ok {
					total += v / 1e6
					sawT = true
				}
				if v, ok := kit.Float(bm["balance_mUsd"]); ok {
					remaining += v / 1e6
					sawR = true
				}
			}
			switch {
			case sawT && sawR:
				used := total - remaining
				if used < 0 {
					used = 0
				}
				limits = append(limits, kit.AmountLimit(id, "", "credits", "Credits", used, total, "usd", nil))
			case sawR:
				limits = append(limits, kit.BalanceLimit(id, "", "credits", "Credits", remaining, "usd"))
			}
		}
		if len(limits) == 0 {
			if v, ok := kit.Float(credits["totalBalance_mUsd"]); ok {
				limits = append(limits, kit.BalanceLimit(id, "", "credits", "Credits", v/1e6, "usd"))
			}
		}
	}

	if pass := kit.Map(payload(es[1])); pass != nil {
		sub := kit.Map(pass["subscription"])
		if sub == nil && (pass["currentPeriodUsageUsd"] != nil || pass["tier"] != nil) {
			sub = pass
		}
		if sub != nil {
			acct.PlanName = planName(kit.Str(sub["tier"]))
			if price := tierPrice(kit.Str(sub["tier"])); price > 0 {
				acct.PlanMonthlyUSD = core.F64(price)
			}
			acct.BillingMode = core.BillingSubscription
			used, uok := kit.Float(sub["currentPeriodUsageUsd"])
			base, bok := kit.Float(sub["currentPeriodBaseCreditsUsd"])
			bonus, _ := kit.Float(sub["currentPeriodBonusCreditsUsd"])
			var resets *time.Time
			for _, k := range []string{"nextBillingAt", "nextRenewalAt", "renewsAt", "renewAt"} {
				if t, ok := kit.ParseTime(sub[k]); ok {
					resets = &t
					break
				}
			}
			if uok && bok {
				limits = append(limits, kit.AmountLimit(id, "", "monthly", "Kilo Pass", maxf(used, 0), maxf(base, 0)+maxf(bonus, 0), "usd", resets))
			}
		}
	}
	_ = now
	return acct, limits, nil
}

func planName(tier string) string {
	switch tier {
	case "tier_19":
		return "Starter"
	case "tier_49":
		return "Pro"
	case "tier_199":
		return "Expert"
	case "":
		return "Kilo Pass"
	}
	return tier
}

func tierPrice(tier string) float64 {
	switch tier {
	case "tier_19":
		return 19
	case "tier_49":
		return 49
	case "tier_199":
		return 199
	}
	return 0
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
