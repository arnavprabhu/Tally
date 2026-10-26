// Package devin reports Devin included daily/weekly quota usage from
// app.devin.ai/api/<org>/billing/quota/usage, with the browser session bearer token and
// the internal organization id (`tally keys set devin` with "org_xxx Bearer <token>", or
// the token alone plus option org / DEVIN_ORGANIZATION). Port of CodexBar Providers/Devin.
package devin

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "devin"

var apiBase = "https://app.devin.ai/api"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Devin",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"DEVIN_BEARER_TOKEN", "DEVIN_AUTHORIZATION"},
			Description: "Devin included daily and weekly quota %",
			Docs:        "app.devin.ai Usage & Limits → DevTools → billing/quota/usage request: `tally keys set devin` with \"<x-cog-org-id> <Authorization>\"",
		},
		CollectFn: collect,
	})
}

// parseCredential accepts "org_x Bearer tok", "Authorization: Bearer tok", "tok", or a cURL capture.
func parseCredential(raw string) (token, org string) {
	s := strings.TrimSpace(raw)
	if h := idekit.CurlHeaders(s); h != nil {
		return idekit.BearerToken(h["authorization"]), h["x-cog-org-id"]
	}
	var rest []string
	for _, f := range strings.Fields(s) {
		lf := strings.ToLower(f)
		switch {
		case (strings.HasPrefix(lf, "org-") || strings.HasPrefix(lf, "org_")) && org == "":
			org = f
		case lf == "bearer" || lf == "authorization:":
		default:
			rest = append(rest, f)
		}
	}
	if len(rest) > 0 {
		token = rest[len(rest)-1]
	}
	return token, org
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	token, org := parseCredential(idekit.Key(env))
	if o := idekit.Opt(env, "org", "DEVIN_ORGANIZATION", "DEVIN_ORG"); o != "" {
		org = o
	}
	if token == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	if org == "" {
		return nil, idekit.Errf(id, "organization id missing: copy x-cog-org-id (org_…) into the key or option org")
	}
	h := map[string]string{"Authorization": "Bearer " + token, "x-cog-org-id": org, "User-Agent": idekit.BrowserUA, "Accept-Language": "en-US,en;q=0.9"}
	var root map[string]any
	var err error
	for _, p := range []string{url.PathEscape(org) + "/billing/quota/usage", "organizations/" + url.PathEscape(org) + "/billing/quota/usage"} {
		if err = idekit.JSON(ctx, env, idekit.Request{URL: apiBase + "/" + p, Header: h}, &root); err == nil {
			break
		}
		if idekit.IsUnauthorized(err) {
			break
		}
	}
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root, org)
}

func pct(v any) (float64, bool) {
	f, ok := idekit.Num(v)
	if !ok {
		return 0, false
	}
	if f < 1 {
		f *= 100
	}
	return f, true
}

// findWindow searches nested objects for a key matching pred holding a percent-ish value.
func findWindow(v any, pred func(string) bool) (float64, *time.Time, bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if !pred(k) {
				continue
			}
			if p, ok := pct(child); ok {
				return p, nil, true
			}
			if m := idekit.Obj(child); m != nil {
				if p, ok := windowPct(m); ok {
					var reset *time.Time
					for kk, vv := range m {
						if strings.Contains(strings.ToLower(kk), "reset") {
							reset = idekit.TimeP(vv)
						}
					}
					return p, reset, true
				}
			}
		}
		for _, child := range x {
			if p, r, ok := findWindow(child, pred); ok {
				return p, r, true
			}
		}
	case []any:
		for _, child := range x {
			if p, r, ok := findWindow(child, pred); ok {
				return p, r, true
			}
		}
	}
	return 0, nil, false
}

func windowPct(m map[string]any) (float64, bool) {
	for _, k := range []string{"used_percent", "usedPercent", "usage_percent", "usagePercent", "percent_used", "percentUsed", "percent"} {
		if p, ok := pct(m[k]); ok {
			return p, true
		}
	}
	for _, k := range []string{"remaining_percent", "remainingPercent", "percent_remaining", "percentRemaining"} {
		if p, ok := pct(m[k]); ok {
			return 100 - p, true
		}
	}
	used, ok1 := idekit.FirstNum(m, "used", "usage", "used_count", "usedCount", "consumed")
	limit, ok2 := idekit.FirstNum(m, "limit", "quota", "total", "max")
	if ok1 && ok2 && limit > 0 {
		return used / limit * 100, true
	}
	return 0, false
}

func parse(root map[string]any, org string) (*core.Result, error) {
	isDaily := func(k string) bool {
		k = strings.ToLower(k)
		return !strings.Contains(k, "hide") && (strings.Contains(k, "daily") || strings.Contains(k, "day"))
	}
	isWeekly := func(k string) bool {
		k = strings.ToLower(k)
		return !strings.Contains(k, "hide") && strings.Contains(k, "week")
	}
	plan := ""
	for _, k := range []string{"plan_name", "planName", "plan", "tier", "subscription_tier"} {
		if s := idekit.Str(root[k]); s != "" {
			plan = idekit.TitleCase(s)
			break
		}
	}
	b := idekit.NewBuilder(id).Account(org, strings.TrimPrefix(strings.TrimPrefix(org, "org/"), "organizations/"), plan, core.BillingSubscription, nil)
	found := false
	if !idekit.Bool(root["hide_daily_quota"]) {
		if p, ok := pct(root["daily_percentage"]); ok {
			b.Pct("daily", "Daily quota", p, idekit.TimeP(root["daily_reset_at"]))
			found = true
		} else if p, r, ok := findWindow(root, isDaily); ok {
			b.Pct("daily", "Daily quota", p, r)
			found = true
		}
	}
	if p, ok := pct(root["weekly_percentage"]); ok {
		b.Pct("weekly", "Weekly quota", p, idekit.TimeP(root["weekly_reset_at"]))
		found = true
	} else if p, r, ok := findWindow(root, isWeekly); ok {
		b.Pct("weekly", "Weekly quota", p, r)
		found = true
	}
	if !found {
		return nil, idekit.Errf(id, "missing Devin quota windows")
	}
	if v, ok := idekit.Num(root["overage_balance"]); ok && v >= 0 {
		b.Balance("overage", "Overage balance", "usd", v, nil)
	} else if c, ok := idekit.Num(root["overage_balance_cents"]); ok && c >= 0 {
		b.Balance("overage", "Overage balance", "usd", c/100, nil)
	}
	return b.Result(), nil
}
