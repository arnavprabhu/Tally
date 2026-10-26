// Package commandcode reports Command Code monthly USD credits and 5-hour / weekly
// rolling limits from api.commandcode.ai billing endpoints. Credentials: a `user_…` API
// key (`tally keys set commandcode`, COMMAND_CODE_API_KEY, or the key `cmd login` stores
// in ~/.commandcode/auth.json) → /alpha routes; or a commandcode.ai session Cookie header
// / bare session token → /internal routes. Port of CodexBar Providers/CommandCode.
package commandcode

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "commandcode"

var apiBase = "https://api.commandcode.ai"

const sessionCookie = "__Secure-commandcode_prod_.session_token"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Command Code",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			EnvKeys:     []string{"COMMAND_CODE_API_KEY"},
			DefaultOn:   true,
			Description: "Command Code monthly credits and 5-hour / weekly limits",
			Docs:        "Uses the key from `cmd login` (~/.commandcode/auth.json) or `tally keys set commandcode` (user_… key or commandcode.ai Cookie header)",
		},
		DetectFn:  func(env *core.Env) bool { return idekit.HasKey(env) || fileKey(env) != "" },
		CollectFn: collect,
	})
}

// fileKey finds a user_… key in ~/.commandcode/auth.json (any string field).
func fileKey(env *core.Env) string {
	data, err := os.ReadFile(filepath.Join(idekit.Home(env), ".commandcode", "auth.json"))
	if err != nil {
		return ""
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		return ""
	}
	return findUserKey(v)
}

func findUserKey(v any) string {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "user_") {
			return x
		}
	case map[string]any:
		for _, k := range []string{"apiKey", "api_key", "key", "token"} {
			if s := findUserKey(x[k]); s != "" {
				return s
			}
		}
		for _, c := range x {
			if s := findUserKey(c); s != "" {
				return s
			}
		}
	case []any:
		for _, c := range x {
			if s := findUserKey(c); s != "" {
				return s
			}
		}
	}
	return ""
}

var plans = map[string]struct {
	name   string
	grant  float64
	priceM float64
}{
	"individual-go":     {"Go", 10, 1},
	"individual-go-v1":  {"Go", 10, 1},
	"individual-goat":   {"GOAT", 70, 0},
	"individual-pro":    {"Pro", 30, 0},
	"individual-pro-v1": {"Pro", 80, 0},
	"individual-max":    {"Max", 150, 0},
	"individual-ultra":  {"Ultra", 300, 0},
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	if raw == "" {
		raw = fileKey(env)
	}
	if raw == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	prefix := "/alpha"
	h := map[string]string{}
	if strings.HasPrefix(idekit.BearerToken(raw), "user_") {
		h["Authorization"] = idekit.Bearer(idekit.BearerToken(raw))
	} else {
		prefix = "/internal"
		h["Cookie"] = idekit.CookieHeader(raw, sessionCookie)
		h["Origin"] = "https://commandcode.ai"
		h["Referer"] = "https://commandcode.ai/"
	}
	var credits map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: apiBase + prefix + "/billing/credits", Header: h}, &credits); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	var subs map[string]any
	_ = idekit.JSON(ctx, env, idekit.Request{URL: apiBase + prefix + "/billing/subscriptions", Header: h}, &subs)
	return parse(credits, subs)
}

func parse(credits, subs map[string]any) (*core.Result, error) {
	c := idekit.Obj(credits["credits"])
	remaining, ok := idekit.Num(c["monthlyCredits"])
	if c == nil || !ok {
		return nil, idekit.Errf(id, "credits response missing monthlyCredits")
	}
	planName, billing := "", core.BillingUnknown
	var price *float64
	grant, hasGrant := idekit.Num(c["monthlyCreditsGranted"])
	var periodEnd any
	if idekit.Bool(subs["success"]) {
		if data := idekit.Obj(subs["data"]); data != nil {
			pid := strings.ToLower(idekit.Str(data["planId"]))
			periodEnd = data["currentPeriodEnd"]
			billing = core.BillingSubscription
			if p, ok := plans[pid]; ok {
				planName, price = p.name, idekit.Price(p.priceM)
				if !hasGrant || grant <= 0 {
					grant, hasGrant = p.grant, true
				}
			} else {
				planName = idekit.TitleCase(strings.TrimPrefix(pid, "individual-"))
			}
		} else if _, has := subs["data"]; has {
			billing, planName = core.BillingFree, "Free"
		}
	}
	b := idekit.NewBuilder(id).Account("", "", planName, billing, price)
	reset := idekit.TimeP(periodEnd)
	if hasGrant && grant > 0 {
		b.Amount("monthly", "Monthly credits", "usd", math.Max(0, math.Min(grant, grant-remaining)), grant, reset)
	} else {
		b.Balance("credits", "Monthly credits left", "usd", remaining, reset)
	}
	wl := idekit.Obj(credits["windowLimits"])
	if wl == nil {
		wl = idekit.Obj(c["windowLimits"])
	}
	for _, w := range []struct{ key, window, label string }{{"fiveHour", "session", "5-hour"}, {"weekly", "weekly", "Weekly"}} {
		m := idekit.Obj(wl[w.key])
		if capv, ok := idekit.Num(m["cap"]); ok && capv > 0 {
			b.Amount(w.window, w.label, "usd", idekit.NumOr(m["used"], 0), capv, idekit.TimeP(m["resetAt"]))
		}
	}
	if p, ok := idekit.Num(c["purchasedCredits"]); ok && p > 0 {
		b.Balance("purchased", "Purchased credits", "usd", p, nil)
	}
	return b.Result(), nil
}
