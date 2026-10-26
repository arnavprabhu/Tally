package factory

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

type endpoints struct{ api, app string }

func requestHeaders(cred string) map[string]string {
	h := map[string]string{
		"Content-Type":     "application/json",
		"Origin":           "https://app.factory.ai",
		"Referer":          "https://app.factory.ai/",
		"x-factory-client": "web-app",
	}
	in := kit.ParseCookieInput(cred)
	if in.Cookie != "" && !strings.HasPrefix(cred, "fk-") {
		h["Cookie"] = in.Cookie
	} else {
		tok := in.Token
		if tok == "" {
			tok = strings.TrimSpace(cred)
		}
		h["Authorization"] = "Bearer " + tok
	}
	return h
}

type authMe struct {
	Organization *struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Subscription *struct {
			FactoryTier     string `json:"factoryTier"`
			OrbSubscription *struct {
				Plan *struct {
					Name string `json:"name"`
				} `json:"plan"`
				Status string `json:"status"`
			} `json:"orbSubscription"`
		} `json:"subscription"`
	} `json:"organization"`
	UserProfile *struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"userProfile"`
}

type billingWindow struct {
	UsedPercent      float64  `json:"usedPercent"`
	WindowEnd        any      `json:"windowEnd"`
	SecondsRemaining *float64 `json:"secondsRemaining"`
}

type limitPool struct {
	FiveHour *billingWindow `json:"fiveHour"`
	Weekly   *billingWindow `json:"weekly"`
	Monthly  *billingWindow `json:"monthly"`
}

type billingLimits struct {
	UsesTokenRateLimitsBilling bool `json:"usesTokenRateLimitsBilling"`
	Limits                     *struct {
		Standard *limitPool `json:"standard"`
		Core     *limitPool `json:"core"`
	} `json:"limits"`
	ExtraUsageBalanceCents *float64 `json:"extraUsageBalanceCents"`
}

type tokenUsage struct {
	UserTokens         *float64 `json:"userTokens"`
	OrgTotalTokensUsed *float64 `json:"orgTotalTokensUsed"`
	TotalAllowance     *float64 `json:"totalAllowance"`
	UsedRatio          *float64 `json:"usedRatio"`
}

type subscriptionUsage struct {
	Usage *struct {
		StartDate any         `json:"startDate"`
		EndDate   any         `json:"endDate"`
		Standard  *tokenUsage `json:"standard"`
		Premium   *tokenUsage `json:"premium"`
	} `json:"usage"`
}

func fetchLimits(ctx context.Context, env *core.Env, ep endpoints, cred string) (core.Account, []core.Limit, error) {
	h := requestHeaders(cred)
	var me authMe
	var meErr error
	for _, base := range []string{ep.api, ep.app} {
		if meErr = kit.FetchJSON(ctx, env.HTTP, "GET", base+"/api/app/auth/me", h, nil, &me); meErr == nil {
			break
		}
	}
	if meErr != nil {
		if kit.IsAuthError(meErr) {
			return core.Account{}, nil, errors.New("factory: credential rejected — check FACTORY_API_KEY / pasted cookie")
		}
		return core.Account{}, nil, errors.New("factory: auth/me: " + meErr.Error())
	}
	acct := accountFrom(me)
	userID := ""
	if me.UserProfile != nil {
		userID = me.UserProfile.ID
	}

	var bl billingLimits
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", ep.api+"/api/billing/limits", h, nil, &bl); err == nil &&
		bl.UsesTokenRateLimitsBilling && bl.Limits != nil && bl.Limits.Standard != nil {
		return acct, tokenRateLimits(bl, acct.AccountKey, env.Now), nil
	}

	q := url.Values{"useCache": {"true"}}
	if userID != "" {
		q.Set("userId", userID)
	}
	var su subscriptionUsage
	var err error
	for _, base := range []string{ep.app, ep.api} {
		if err = kit.FetchJSON(ctx, env.HTTP, "GET", base+"/api/organization/subscription/usage?"+q.Encode(), h, nil, &su); err == nil {
			break
		}
	}
	if err != nil {
		return acct, nil, errors.New("factory: subscription usage: " + err.Error())
	}
	return acct, subscriptionLimits(su, acct.AccountKey), nil
}

func accountFrom(me authMe) core.Account {
	a := core.Account{Provider: id, BillingMode: core.BillingSubscription}
	raw := ""
	if me.UserProfile != nil {
		a.Label = me.UserProfile.Email
		raw = me.UserProfile.Email
		if raw == "" {
			raw = me.UserProfile.ID
		}
	}
	if o := me.Organization; o != nil {
		if a.Label == "" {
			a.Label = o.Name
		}
		if raw == "" {
			raw = o.ID
		}
		if s := o.Subscription; s != nil {
			var parts []string
			if s.FactoryTier != "" {
				parts = append(parts, "Factory "+strings.ToUpper(s.FactoryTier[:1])+s.FactoryTier[1:])
			}
			if s.OrbSubscription != nil && s.OrbSubscription.Plan != nil && s.OrbSubscription.Plan.Name != "" &&
				!strings.Contains(strings.ToLower(s.OrbSubscription.Plan.Name), "factory") {
				parts = append(parts, s.OrbSubscription.Plan.Name)
			}
			a.PlanName = strings.Join(parts, " - ")
		}
	}
	a.AccountKey = core.AccountKey(raw)
	return a
}

func (w *billingWindow) resetAt(now time.Time) *time.Time {
	if w.SecondsRemaining != nil && *w.SecondsRemaining > 0 {
		t := now.Add(time.Duration(*w.SecondsRemaining * float64(time.Second)))
		return &t
	}
	if t, ok := kit.ParseTime(w.WindowEnd); ok && t.After(now) {
		return &t
	}
	return nil
}

func (w *billingWindow) used(now time.Time) float64 {
	// Factory leaves stale values after short rolling windows expire; treat as reset.
	if w.resetAt(now) == nil && w.WindowEnd != nil && w.SecondsRemaining == nil {
		return 0
	}
	return kit.ClampPct(w.UsedPercent)
}

func tokenRateLimits(bl billingLimits, account string, now time.Time) []core.Limit {
	var out []core.Limit
	add := func(p *limitPool, prefix, labelPrefix string) {
		if p == nil {
			return
		}
		for _, w := range []struct {
			win           *billingWindow
			window, label string
		}{{p.FiveHour, "session", "5-hour"}, {p.Weekly, "weekly", "7-day"}, {p.Monthly, "monthly", "Monthly"}} {
			if w.win == nil {
				continue
			}
			out = append(out, kit.PercentLimit(id, account, prefix+w.window, labelPrefix+w.label, w.win.used(now), w.win.resetAt(now)))
		}
	}
	add(bl.Limits.Standard, "", "")
	if c := bl.Limits.Core; c != nil {
		has := false
		for _, w := range []*billingWindow{c.FiveHour, c.Weekly, c.Monthly} {
			if w != nil && (w.UsedPercent > 0 || w.WindowEnd != nil || w.SecondsRemaining != nil) {
				has = true
			}
		}
		if has {
			add(c, "core_", "Core ")
		}
	}
	if bl.ExtraUsageBalanceCents != nil {
		out = append(out, kit.BalanceLimit(id, account, "credits", "Extra usage balance", *bl.ExtraUsageBalanceCents/100, "usd"))
	}
	return out
}

func subscriptionLimits(su subscriptionUsage, account string) []core.Limit {
	if su.Usage == nil {
		return nil
	}
	var resets *time.Time
	if t, ok := kit.ParseTime(su.Usage.EndDate); ok {
		resets = &t
	}
	var out []core.Limit
	for _, p := range []struct {
		u             *tokenUsage
		window, label string
	}{{su.Usage.Standard, "monthly", "Standard tokens"}, {su.Usage.Premium, "monthly_premium", "Premium tokens"}} {
		if p.u == nil {
			continue
		}
		used := 0.0
		if p.u.UserTokens != nil {
			used = *p.u.UserTokens
		}
		if p.u.OrgTotalTokensUsed != nil && *p.u.OrgTotalTokensUsed > used {
			used = *p.u.OrgTotalTokensUsed
		}
		allow := 0.0
		if p.u.TotalAllowance != nil {
			allow = *p.u.TotalAllowance
		}
		const unlimited = 1e12
		var l core.Limit
		if allow > 0 && allow <= unlimited {
			l = kit.AmountLimit(id, account, p.window, p.label, used, allow, "tokens", resets)
		} else {
			l = core.Limit{Provider: id, AccountKey: account, Window: p.window, Label: p.label, Used: core.F64(used), Unit: "tokens", ResetsAt: resets}
		}
		if r := p.u.UsedRatio; r != nil && *r >= 0 && *r <= 1.001 && !(*r == 0 && used > 0) {
			l.UsedPercent = core.F64(kit.ClampPct(*r * 100))
		}
		if l.UsedPercent == nil && used == 0 && allow == 0 {
			continue
		}
		out = append(out, l)
	}
	return out
}
