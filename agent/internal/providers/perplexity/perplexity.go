// Package perplexity ports CodexBar's Perplexity provider (Resources/Plugins/perplexity.js):
// recurring (Pro/Max), promotional and purchased API credits from
// www.perplexity.ai/rest/billing/credits. CodexBar reads the browser session
// cookie; Tally uses the session token / Cookie header stored with
// `tally keys set perplexity` (CodexBar's manual "Environment session" option).
package perplexity

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "perplexity"

var creditsURL = "https://www.perplexity.ai/rest/billing/credits?version=2.18&source=default"

var sessionNames = []string{"__Secure-authjs.session-token", "authjs.session-token", "__Secure-next-auth.session-token", "next-auth.session-token"}

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Perplexity",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"PERPLEXITY_SESSION_TOKEN", "PERPLEXITY_COOKIE"},
			DefaultOn:   true,
			Description: "Perplexity Pro/Max recurring, bonus and purchased credits (web session)",
			Docs:        "tally keys set perplexity with the __Secure-authjs.session-token cookie value (or a full Cookie header)",
		},
		Fetch: fetch,
	})
}

// cookies builds candidate Cookie headers from a bare token or a Cookie header
// (joining chunked "<name>.0", "<name>.1" cookies).
func cookies(raw string) []string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	if !strings.Contains(text, "=") && !strings.Contains(text, ";") {
		out := make([]string, len(sessionNames))
		for i, n := range sessionNames {
			out[i] = n + "=" + text
		}
		return out
	}
	header := apikit.NormalizeCookie(text)
	pairs := map[string][2]string{}
	for _, p := range strings.Split(header, ";") {
		p = strings.TrimSpace(p)
		if i := strings.Index(p, "="); i > 0 && p[i+1:] != "" {
			pairs[strings.ToLower(p[:i])] = [2]string{p[:i], p[i+1:]}
		}
	}
	for _, want := range sessionNames {
		lw := strings.ToLower(want)
		if d, ok := pairs[lw]; ok {
			return []string{d[0] + "=" + d[1]}
		}
		type chunk struct {
			idx int
			val string
		}
		var chunks []chunk
		for name, pv := range pairs {
			if !strings.HasPrefix(name, lw+".") {
				continue
			}
			if n, err := strconv.Atoi(name[len(lw)+1:]); err == nil && n >= 0 {
				chunks = append(chunks, chunk{n, pv[1]})
			}
		}
		sort.Slice(chunks, func(i, j int) bool { return chunks[i].idx < chunks[j].idx })
		ok := len(chunks) > 0
		var b strings.Builder
		for i, c := range chunks {
			if c.idx != i {
				ok = false
				break
			}
			b.WriteString(c.val)
		}
		if ok {
			return []string{want + "=" + b.String()}
		}
	}
	return nil
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Perplexity", map[string]string{
		"Origin":     "https://www.perplexity.ai",
		"Referer":    "https://www.perplexity.ai/account/usage",
		"User-Agent": apikit.BrowserUA,
	})
	var data map[string]any
	rejected := false
	for _, ck := range cookies(raw) {
		resp, err := c.Do(ctx, apikit.Request{URL: creditsURL, Headers: map[string]string{"Cookie": ck}})
		if err != nil {
			return err
		}
		if resp.Status == 401 || resp.Status == 403 {
			rejected = true
			continue
		}
		if !resp.OK() {
			return &apikit.StatusError{Name: "Perplexity", Status: resp.Status}
		}
		v, err := resp.Any()
		if data = apikit.Obj(v); err != nil || data == nil {
			return fmt.Errorf("perplexity: invalid credits JSON")
		}
		break
	}
	if data == nil {
		if rejected {
			return fmt.Errorf("perplexity: session token is invalid or expired")
		}
		return fmt.Errorf("perplexity: no session-token cookie found in the configured value")
	}
	get := func(snake, camel string) any { return apikit.First(data, snake, camel) }
	renewal, ok := apikit.Num(get("renewal_date_ts", "renewalDateTs"))
	totalUsage, ok2 := apikit.Num(get("total_usage_cents", "totalUsageCents"))
	grantsRaw := get("credit_grants", "creditGrants")
	grants := apikit.Arr(grantsRaw)
	if !ok || !ok2 || grantsRaw == nil {
		return fmt.Errorf("perplexity: invalid credit fields")
	}
	purchasedField, _ := apikit.Num(get("current_period_purchased_cents", "currentPeriodPurchasedCents"))
	nowS := float64(r.Now().Unix())
	var recurring, promo, purchased float64
	var promoExpiry float64
	for _, g := range grants {
		gm := apikit.Obj(g)
		amt, _ := apikit.Num(apikit.First(gm, "amount_cents", "amountCents"))
		exp, hasExp := apikit.Num(apikit.First(gm, "expires_at_ts", "expiresAtTs"))
		switch apikit.Str(gm["type"]) {
		case "recurring":
			recurring += amt
		case "purchased":
			purchased += amt
		case "promotional":
			if !hasExp || exp > nowS {
				promo += amt
				if hasExp && (promoExpiry == 0 || exp < promoExpiry) {
					promoExpiry = exp
				}
			}
		}
	}
	recurring, promo = max(0, recurring), max(0, promo)
	purchased = max(purchased, purchasedField, 0)
	remaining := totalUsage
	recurringUsed := min(remaining, recurring)
	remaining -= recurringUsed
	purchasedUsed := min(remaining, purchased)
	remaining -= purchasedUsed
	promoUsed := min(remaining, promo)

	plan := ""
	price := 0.0
	switch {
	case recurring <= 0:
	case recurring < 5000:
		plan, price = "Pro", 20
	default:
		plan, price = "Max", 200
	}
	billing := core.BillingAPI
	if plan != "" {
		billing = core.BillingSubscription
	}
	r.SetAccount("", "Perplexity (web session)", plan, billing)
	if price > 0 {
		r.SetPlan("", price)
	}
	resets := apikit.TimePtr(time.Unix(int64(renewal), 0))
	if recurring > 0 {
		r.Window("monthly", "Recurring API credits", recurringUsed/100, recurring/100, "usd", resets)
	}
	if promo > 0 {
		var exp *time.Time
		if promoExpiry > 0 {
			exp = apikit.TimePtr(time.Unix(int64(promoExpiry), 0))
		}
		r.Window("bonus_credits", "Bonus credits", promoUsed/100, promo/100, "usd", exp)
	}
	if purchased > 0 {
		r.Window("credits", "Purchased credits", purchasedUsed/100, purchased/100, "usd", nil)
	}
	if bal, ok := apikit.Num(get("balance_cents", "balanceCents")); ok {
		r.Balance("balance", "Credit balance", bal/100, "usd")
	}
	return nil
}
