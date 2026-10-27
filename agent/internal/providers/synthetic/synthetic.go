// Package synthetic ports CodexBar's Synthetic provider (Resources/Plugins/synthetic.js):
// subscription quotas (rolling 5-hour, weekly token/credit, search hourly) from
// api.synthetic.new/v2/quotas.
package synthetic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "synthetic"

var quotasURL = "https://api.synthetic.new/v2/quotas"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Synthetic",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"SYNTHETIC_API_KEY"},
			DefaultOn:   true,
			Description: "Synthetic subscription quotas (5-hour, weekly, search)",
			Docs:        "tally keys set synthetic (Synthetic API key)",
		},
		Fetch: fetch,
	})
}

var (
	labelKeys            = []string{"name", "label", "type", "period", "scope", "title", "id"}
	percentUsedKeys      = []string{"percentUsed", "usedPercent", "usagePercent", "usage_percent", "used_percent", "percent_used", "percent"}
	percentRemainingKeys = []string{"percentRemaining", "remainingPercent", "remaining_percent", "percent_remaining"}
	limitKeys            = []string{"limit", "messageLimit", "message_limit", "messages", "maxRequests", "max_requests", "requestLimit", "request_limit", "quota", "max", "total", "capacity", "allowance"}
	usedKeys             = []string{"used", "usage", "usedMessages", "used_messages", "messagesUsed", "messages_used", "requests", "requestCount", "request_count", "consumed", "spent"}
	remainingKeys        = []string{"remaining", "left", "available", "balance"}
	resetKeys            = []string{"resetAt", "reset_at", "resetsAt", "resets_at", "renewAt", "renew_at", "renewsAt", "renews_at", "nextTickAt", "next_tick_at", "nextRegenAt", "next_regen_at", "periodEnd", "period_end", "expiresAt", "expires_at", "endAt", "end_at"}
	planKeys             = []string{"plan", "planName", "plan_name", "subscription", "subscriptionPlan", "tier", "package", "packageName"}
)

type quota struct {
	label   string
	pct     float64
	resets  *time.Time
	credits *[2]float64 // used, limit (USD)
}

func isQuota(m map[string]any) bool {
	if m == nil {
		return false
	}
	for _, ks := range [][]string{limitKeys, usedKeys, remainingKeys, percentUsedKeys, percentRemainingKeys} {
		if _, ok := apikit.FirstNum(m, ks...); ok {
			return true
		}
	}
	return false
}

// normPct: Synthetic's percent fields are 0–100 (e.g. weeklyTokenLimit.percentRemaining
// 98.06 alongside remainingCredits/maxCredits = 35.30/36). Don't rescale small values:
// the old "v <= 1 → ×100" guess turned 1% into 100%.
func normPct(v float64) float64 { return v }

func parseQuota(m map[string]any, label string) *quota {
	var pct float64
	have := false
	if v, ok := apikit.FirstNum(m, percentUsedKeys...); ok {
		pct, have = normPct(v), true
	} else if v, ok := apikit.FirstNum(m, percentRemainingKeys...); ok {
		pct, have = 100-normPct(v), true
	}
	if !have {
		limit, hasL := apikit.FirstNum(m, limitKeys...)
		used, hasU := apikit.FirstNum(m, usedKeys...)
		rem, hasR := apikit.FirstNum(m, remainingKeys...)
		if !hasL && hasU && hasR {
			limit, hasL = used+rem, true
		}
		if !hasU && hasL && hasR {
			used, hasU = limit-rem, true
		}
		if hasL && hasU && limit > 0 {
			pct, have = used/limit*100, true
		}
	}
	if !have {
		return nil
	}
	q := &quota{label: label, pct: apikit.Clamp(pct, 0, 100)}
	if q.label == "" {
		q.label = apikit.FirstStr(m, labelKeys...)
	}
	for _, k := range resetKeys {
		if m[k] != nil {
			if t := apikit.AnyTime(m[k]); t != nil {
				q.resets = t
				break
			}
		}
	}
	if maxC, ok := apikit.FirstNum(m, "maxCredits", "max_credits"); ok {
		used := maxC * q.pct / 100
		if u, ok := apikit.FirstNum(m, "usedCredits", "used_credits"); ok {
			used = u
		} else if rem, ok := apikit.FirstNum(m, "remainingCredits", "remaining_credits"); ok {
			used = max(0, maxC-rem)
		}
		q.credits = &[2]float64{used, maxC}
	}
	return q
}

func collect(v any) []map[string]any {
	switch x := v.(type) {
	case []any:
		var out []map[string]any
		for _, e := range x {
			out = append(out, collect(e)...)
		}
		return out
	case map[string]any:
		if isQuota(x) {
			return []map[string]any{x}
		}
		var out []map[string]any
		for _, k := range apikit.SortedKeys(x) {
			out = append(out, collect(x[k])...)
		}
		return out
	}
	return nil
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Synthetic", apikit.Bearer(key))
	resp, err := c.Get(ctx, quotasURL, nil)
	if err != nil {
		return err
	}
	v, err := resp.Any()
	if err != nil {
		return fmt.Errorf("synthetic: invalid JSON")
	}
	root := apikit.Obj(v)
	if a := apikit.Arr(v); a != nil {
		root = map[string]any{"quotas": a}
	}
	if root == nil {
		return fmt.Errorf("synthetic: expected an object or array")
	}
	data := apikit.Obj(root["data"])
	pick := func(path ...string) map[string]any {
		if m := apikit.Obj(apikit.Path(root, path...)); isQuota(m) {
			return m
		}
		if m := apikit.Obj(apikit.Path(data, path...)); isQuota(m) {
			return m
		}
		return nil
	}
	plan := apikit.FirstStr(root, planKeys...)
	if plan == "" && data != nil {
		plan = apikit.FirstStr(data, planKeys...)
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)

	type slot struct {
		window, label string
		q             *quota
	}
	var slots []slot
	five, weekly, search := pick("rollingFiveHourLimit"), pick("weeklyTokenLimit"), pick("search", "hourly")
	if five != nil || weekly != nil || search != nil {
		if five != nil {
			slots = append(slots, slot{"session", "Rolling five-hour limit", parseQuota(five, "Rolling five-hour limit")})
		}
		if weekly != nil {
			slots = append(slots, slot{"weekly", "Weekly token limit", parseQuota(weekly, "Weekly token limit")})
		}
		if search != nil {
			slots = append(slots, slot{"search_hourly", "Search hourly", parseQuota(search, "Search hourly")})
		}
	} else {
		var cands []any
		for _, k := range []string{"quotas", "quota", "limits", "usage", "entries", "subscription", "data"} {
			cands = append(cands, root[k])
		}
		for _, k := range []string{"quotas", "quota", "limits", "usage", "entries", "subscription"} {
			cands = append(cands, data[k])
		}
		for _, cand := range cands {
			found := collect(cand)
			if len(found) == 0 {
				continue
			}
			used := map[string]int{}
			for i, m := range found {
				q := parseQuota(m, "")
				if q == nil {
					continue
				}
				w := windowFor(q.label, i)
				used[w]++
				if used[w] > 1 {
					w = fmt.Sprintf("%s_%d", w, used[w])
				}
				slots = append(slots, slot{w, q.label, q})
			}
			break
		}
	}
	n := 0
	creditsDone := false
	for _, s := range slots {
		if s.q == nil {
			continue
		}
		label := s.label
		if label == "" {
			label = s.q.label
		}
		r.Percent(s.window, label, s.q.pct, s.q.resets)
		n++
		if s.q.credits != nil && !creditsDone {
			r.Window(s.window+"_credits", label+" (credits)", s.q.credits[0], s.q.credits[1], "usd", s.q.resets)
			creditsDone = true
		}
	}
	if n == 0 {
		return fmt.Errorf("synthetic: missing quota data")
	}
	return nil
}

func windowFor(label string, i int) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "five") || strings.Contains(l, "5h") || strings.Contains(l, "5-hour") || strings.Contains(l, "session"):
		return "session"
	case strings.Contains(l, "week"):
		return "weekly"
	case strings.Contains(l, "month"):
		return "monthly"
	case strings.Contains(l, "day") || strings.Contains(l, "daily"):
		return "daily"
	case l != "":
		var b strings.Builder
		for _, r := range l {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
				b.WriteByte('_')
			}
		}
		return strings.Trim(b.String(), "_")
	}
	return fmt.Sprintf("quota_%d", i+1)
}
