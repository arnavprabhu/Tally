// Package chutes ports CodexBar's Chutes provider (Resources/Plugins/chutes.js):
// subscription quotas (rolling 4-hour + monthly) from api.chutes.ai
// /users/me/subscription_usage, falling back to /users/me/quotas +
// /users/me/quota_usage/{chute_id} when the subscription payload lacks a window.
package chutes

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const id = "chutes"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Chutes",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"CHUTES_API_KEY"},
			DefaultOn:   true,
			Description: "Chutes subscription quotas (rolling 4-hour and monthly)",
			Docs:        "tally keys set chutes (Chutes API key); optional base_url / CHUTES_API_URL",
		},
		Fetch: fetch,
	})
}

var (
	rollingPayloadKeys = []string{"rolling", "rollingwindow", "rolling4h", "fourhour", "fourhourusage", "window4h"}
	monthlyPayloadKeys = []string{"monthly", "monthlyusage", "subscription", "subscriptionusage", "billingperiod"}
	containerKeys      = []string{"quotas", "quota", "quotausage", "limits", "usage", "entries", "subscriptionusage"}
	labelKeys          = []string{"label", "name", "title", "type", "quotatype", "period", "window", "windowname", "chuteid"}
	limitKeys          = []string{"limit", "cap", "max", "maximum", "quota", "quotalimit", "monthlycap", "monthlylimit", "requestlimit", "tokenlimit", "hardlimit", "total"}
	usedKeys           = []string{"used", "usage", "usedamount", "consumed", "consumedamount", "current", "currentusage", "requests", "requestcount", "tokens", "tokenusage", "monthlyusage"}
	remainingKeys      = []string{"remaining", "available", "balance", "left", "remainingamount", "availableamount"}
	pctUsedKeys        = []string{"percentused", "usagepercent", "usedpercent", "utilization", "utilizationpercent"}
	pctRemainingKeys   = []string{"percentremaining", "remainingpercent"}
	resetKeys          = []string{"resetat", "resetsat", "resettime", "nextresetat", "renewsat", "renewalat", "periodend", "currentperiodend", "expiresat", "windowend", "endtime"}
	unitKeys           = []string{"unit", "units", "currency", "quotaunit"}
	activeKeys         = []string{"active", "isactive", "subscriptionactive", "hassubscription"}
	statusKeys         = []string{"status", "state", "subscriptionstatus"}
	planKeys           = []string{"planname", "plan", "tier", "subscriptionplan", "subscriptiontier"}
)

type window struct {
	label   string
	unit    string
	pct     float64
	minutes int
	resets  *time.Time
	used    *float64
	limit   *float64
	sig     string
}

func num(m map[string]any, keys []string) (float64, bool) {
	v := apikit.FoldGet(m, keys...)
	if _, isMap := v.(map[string]any); isMap {
		return 0, false
	}
	return apikit.Num(v)
}

var minutesRe = regexp.MustCompile(`^([+]?(?:\d+\.?\d*|\.\d+))(.+)$`)

func windowMinutes(m map[string]any) int {
	for _, u := range []struct {
		keys []string
		mult float64
	}{
		{[]string{"windowminutes", "periodminutes", "durationminutes"}, 1},
		{[]string{"windowhours", "periodhours", "durationhours"}, 60},
		{[]string{"windowdays", "perioddays", "durationdays"}, 1440},
		{[]string{"windowseconds", "periodseconds", "durationseconds"}, 1.0 / 60},
	} {
		if n, ok := num(m, u.keys); ok {
			return int(math.Round(n * u.mult))
		}
	}
	s := strings.ReplaceAll(strings.ToLower(apikit.Str(apikit.FoldGet(m, "window", "period", "interval", "duration"))), " ", "")
	if mm := minutesRe.FindStringSubmatch(s); mm != nil {
		n, _ := strconv.ParseFloat(mm[1], 64)
		unit := mm[2]
		mult := 0.0
		switch {
		case strings.HasPrefix(unit, "min") || unit == "m":
			mult = 1
		case strings.HasPrefix(unit, "hour") || strings.HasPrefix(unit, "hr") || unit == "h":
			mult = 60
		case strings.HasPrefix(unit, "day") || unit == "d":
			mult = 1440
		case strings.HasPrefix(unit, "month") || unit == "mo":
			mult = 43200
		}
		if n > 0 && mult > 0 {
			return int(math.Round(n * mult))
		}
	}
	return 0
}

func parseQuota(m map[string]any, label string, minutes int) *window {
	if m == nil {
		return nil
	}
	limit, hasL := num(m, limitKeys)
	used, hasU := num(m, usedKeys)
	rem, hasR := num(m, remainingKeys)
	norm := func(v float64) float64 {
		if math.Abs(v) < 1 {
			v *= 100
		}
		return apikit.Clamp(v, 0, 100)
	}
	total, hasT := limit, hasL
	if !hasT && hasU && hasR {
		total, hasT = used+rem, true
	}
	consumed, hasC := used, hasU
	if !hasC && hasT && hasR {
		consumed, hasC = total-rem, true
	}
	var pct float64
	switch {
	// Absolute counts are unambiguous; the percent fields' unit (fraction vs 0–100)
	// is undocumented, so the value-based guess in norm is only a fallback.
	case hasT && total > 0 && hasC:
		pct = consumed / total * 100
	case func() bool { v, ok := num(m, pctUsedKeys); pct = norm(v); return ok }():
	case func() bool { v, ok := num(m, pctRemainingKeys); pct = 100 - norm(v); return ok }():
	default:
		return nil
	}
	w := &window{label: apikit.Str(apikit.FoldGet(m, labelKeys...)), unit: apikit.Str(apikit.FoldGet(m, unitKeys...)), pct: apikit.Clamp(pct, 0, 100)}
	if w.label == "" {
		w.label = label
	}
	if w.unit == "" {
		w.unit = "credits"
	}
	if mins := windowMinutes(m); mins > 0 {
		w.minutes = mins
	} else {
		w.minutes = minutes
	}
	w.resets = apikit.AnyTime(apikit.FoldGet(m, resetKeys...))
	if hasL && limit > 0 {
		w.limit = core.F64(limit)
		if hasU {
			w.used = core.F64(used)
		} else if hasR {
			w.used = core.F64(max(0, limit-rem))
		}
	}
	w.sig = fmt.Sprintf("%s|%s|%.6f|%d", w.label, w.unit, w.pct, w.minutes)
	return w
}

func (w *window) kind() string {
	l := strings.ToLower(w.label + " " + w.unit)
	if regexp.MustCompile(`rolling|4h|4 h|4-hour|four hour|four-hour`).MatchString(l) || w.minutes == 240 {
		return "rolling"
	}
	if regexp.MustCompile(`month|billing|subscription`).MatchString(l) || w.minutes >= 40320 {
		return "monthly"
	}
	return ""
}

type parsed struct {
	rolling, monthly *window
	fallback         []*window
	plan             string
	active           *bool
}

func parse(v any) *parsed {
	root := apikit.Obj(v)
	if a := apikit.Arr(v); a != nil {
		root = map[string]any{"quotas": a}
	}
	if root == nil {
		root = map[string]any{}
	}
	data := apikit.Obj(apikit.FoldGet(root, "data", "result"))
	if data == nil {
		data = root
	}
	dict := func(keys []string) map[string]any {
		if m := apikit.Obj(apikit.FoldGet(root, keys...)); m != nil {
			return m
		}
		return apikit.Obj(apikit.FoldGet(data, keys...))
	}
	sub := dict([]string{"subscription", "subscriptionusage", "currentsubscription", "plan"})
	ctxStr := func(keys []string) string {
		for _, m := range []map[string]any{root, data, sub} {
			if s := apikit.Str(apikit.FoldGet(m, keys...)); s != "" {
				return s
			}
		}
		return ""
	}
	p := &parsed{plan: ctxStr(planKeys)}
	for _, m := range []map[string]any{root, data, sub} {
		if b, ok := apikit.Bool(apikit.FoldGet(m, activeKeys...)); ok {
			p.active = &b
			break
		}
	}
	if p.active == nil {
		st := strings.ToLower(ctxStr(statusKeys))
		if strings.Contains(st, "active") && !strings.Contains(st, "inactive") {
			p.active = new(bool)
			*p.active = true
		} else if regexp.MustCompile(`free|inactive|cancel|none|expired`).MatchString(st) {
			p.active = new(bool)
		}
	}
	var windows []*window
	seen := map[string]bool{}
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			if w := parseQuota(t, "", 0); w != nil && !seen[w.sig] {
				seen[w.sig] = true
				windows = append(windows, w)
			}
			for _, k := range apikit.SortedKeys(t) {
				walk(t[k])
			}
		}
	}
	for _, x := range []any{apikit.FoldGet(root, containerKeys...), apikit.FoldGet(data, containerKeys...), data, root} {
		walk(x)
	}
	if rp := dict(rollingPayloadKeys); rp != nil {
		p.rolling = parseQuota(rp, "4-hour quota", 240)
	}
	if p.rolling == nil {
		for _, w := range windows {
			if w.kind() == "rolling" {
				p.rolling = w
				break
			}
		}
	}
	if mp := dict(monthlyPayloadKeys); mp != nil {
		p.monthly = parseQuota(mp, "Monthly quota", 43200)
	}
	if p.monthly == nil {
		for _, w := range windows {
			if w.kind() == "monthly" {
				p.monthly = w
				break
			}
		}
	}
	for _, w := range windows {
		if (p.rolling == nil || w.sig != p.rolling.sig) && (p.monthly == nil || w.sig != p.monthly.sig) {
			p.fallback = append(p.fallback, w)
		}
	}
	return p
}

const defaultBase = "https://api.chutes.ai"

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	base := strings.TrimRight(apikit.Setting(env, "base_url", "CHUTES_API_URL"), "/")
	if base == "" {
		base = defaultBase
	} else if err := safehttp.CheckOverride(base, defaultBase); err != nil {
		// The override receives the API key: only chutes.ai hosts (or loopback).
		return fmt.Errorf("chutes: base_url: %w", err)
	}
	c := apikit.NewClient(env, "Chutes", apikit.Bearer(key))
	get := func(path string) (any, error) {
		resp, err := c.Get(ctx, base+"/users/me/"+path, nil)
		if err != nil {
			if apikit.IsStatus(err, 401, 403) {
				return nil, fmt.Errorf("chutes: API key was rejected")
			}
			return nil, err
		}
		v, err := resp.Any()
		if err != nil {
			return nil, fmt.Errorf("chutes: invalid JSON")
		}
		return v, nil
	}
	sv, err := get("subscription_usage")
	if err != nil {
		return err
	}
	sub := parse(sv)
	if sub.rolling == nil || sub.monthly == nil {
		if qv, err := get("quotas"); err == nil {
			list := apikit.Arr(qv)
			if list == nil {
				root := apikit.Obj(qv)
				for _, cand := range []any{root["quotas"], root["data"], apikit.Path(root, "data", "quotas")} {
					if a := apikit.Arr(cand); a != nil {
						list = a
						break
					}
				}
			}
			var enriched []any
			for _, item := range list {
				def := apikit.Obj(item)
				if def == nil {
					continue
				}
				merged := map[string]any{}
				for k, v := range def {
					merged[k] = v
				}
				qid := apikit.FirstStr(def, "chute_id", "chuteId", "id")
				if qid != "" {
					if uv, err := get("quota_usage/" + url.PathEscape(qid)); err == nil {
						u := apikit.Obj(uv)
						if d := apikit.Obj(u["data"]); d != nil {
							u = d
						} else if d := apikit.Obj(u["result"]); d != nil {
							u = d
						}
						for k, v := range u {
							merged[k] = v
						}
					} else if strings.Contains(err.Error(), "rejected") {
						return err
					}
				}
				enriched = append(enriched, merged)
			}
			q := parse(map[string]any{"quotas": enriched})
			if len(enriched) == 0 {
				q = parse(qv)
			}
			if sub.rolling == nil {
				sub.rolling = q.rolling
			}
			if sub.monthly == nil {
				sub.monthly = q.monthly
			}
			sub.fallback = append(sub.fallback, q.fallback...)
		} else if strings.Contains(err.Error(), "rejected") {
			return err
		}
	}
	plan := sub.plan
	if plan == "" && sub.active != nil && !*sub.active {
		plan = "No active subscription"
	}
	r.SetKeyAccount(key, plan, core.BillingSubscription)
	add := func(name, label string, w *window) {
		if w == nil {
			return
		}
		if w.label != "" {
			label = w.label
		}
		l := core.Limit{Window: name, Label: label, UsedPercent: core.F64(w.pct), Unit: "percent", ResetsAt: w.resets}
		if w.used != nil && w.limit != nil {
			l.Used, l.Limit = w.used, w.limit
			l.Unit = "credits"
			if w.unit == "requests" || w.unit == "tokens" {
				l.Unit = w.unit
			}
		}
		r.AddLimit(l)
	}
	// Mirror chutesSnapshot: primary = rolling (else first fallback when no monthly),
	// secondary = monthly (else the next fallback).
	primary, secondary := sub.rolling, sub.monthly
	fb := sub.fallback
	if primary == nil && secondary == nil && len(fb) > 0 {
		primary, fb = fb[0], fb[1:]
	}
	if secondary == nil && len(fb) > 0 {
		secondary = fb[0]
	}
	nameFor := func(w *window, def string) string {
		if w == sub.rolling || w == sub.monthly {
			return def
		}
		if wn := apikit.WindowName(w.minutes); wn != "" {
			return wn
		}
		return def
	}
	if primary != nil {
		add(nameFor(primary, "rolling_4h"), "Rolling 4-hour quota", primary)
	}
	if secondary != nil {
		add(nameFor(secondary, "monthly"), "Monthly quota", secondary)
	}
	if primary == nil && secondary == nil {
		apikit.Logf(env, "chutes: no quota windows reported")
	}
	return nil
}
