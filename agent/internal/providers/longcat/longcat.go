// Package longcat ports CodexBar's LongCat provider (Resources/Plugins/longcat.js):
// token-pack / token-plan usage and fuel-pack balance from the longcat.chat
// console API. LongCat's public API exposes no usage endpoint, so the console
// session Cookie header is stored with `tally keys set longcat` (CodexBar's
// LONGCAT_MANUAL_COOKIE).
package longcat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "longcat"

var origin = "https://longcat.chat"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "LongCat",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"LONGCAT_MANUAL_COOKIE"},
			DefaultOn:   true,
			Description: "LongCat token-pack usage and fuel-pack balance (console session cookie)",
			Docs:        "tally keys set longcat with a Cookie header copied from longcat.chat/platform/usage",
		},
		Fetch: fetch,
	})
}

type errExpired struct{}

func (errExpired) Error() string {
	return "longcat: session is invalid or expired — copy a fresh longcat.chat Cookie header"
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	cookie := apikit.NormalizeCookie(raw)
	if cookie == "" {
		return fmt.Errorf("longcat: configured value is not a Cookie header")
	}
	c := apikit.NewClient(env, "LongCat", map[string]string{
		"Accept":          "application/json, text/plain, */*",
		"Origin":          origin,
		"Referer":         origin + "/platform/usage",
		"Accept-Language": "en-US,en;q=0.9",
		"User-Agent":      apikit.BrowserUA,
		"Cookie":          cookie,
	})
	request := func(path string, post bool) (map[string]any, error) {
		rq := apikit.Request{URL: origin + path, NoRedirect: true}
		if post {
			rq.Method, rq.Body = "POST", map[string]any{}
		}
		resp, err := c.Do(ctx, rq)
		if err != nil {
			return nil, err
		}
		if resp.Status == 401 || resp.Status == 403 || (resp.Status >= 300 && resp.Status < 400) {
			return nil, errExpired{}
		}
		if !resp.OK() {
			return nil, fmt.Errorf("longcat: HTTP %d for %s", resp.Status, path)
		}
		v, err := resp.Any()
		env := apikit.Obj(v)
		if err != nil || env == nil {
			return nil, fmt.Errorf("longcat: invalid response (not a JSON object)")
		}
		if cv, has := env["code"]; has {
			code, ok := apikit.Num(cv)
			if !ok {
				return nil, fmt.Errorf("longcat: invalid response code")
			}
			switch int64(code) {
			case 0, 200:
			case 401, 403:
				return nil, errExpired{}
			default:
				return nil, fmt.Errorf("longcat: %s", firstNonEmpty(apikit.Str(env["message"]), apikit.Str(env["msg"]), fmt.Sprintf("code %d", int64(code))))
			}
		}
		if d, has := env["data"]; has {
			if m := apikit.Obj(d); m != nil {
				return m, nil
			}
			return nil, fmt.Errorf("longcat: data was not an object")
		}
		return env, nil
	}
	account, err := request("/api/v1/user-current", false)
	if err != nil {
		return err
	}
	name := firstNonEmpty(apikit.Str(account["name"]), apikit.Str(account["nickName"]))
	uid := apikit.Str(account["id"])
	if uid == "" {
		uid = apikit.Str(account["userId"])
	}
	if uid != "" {
		r.SetAccount(id+":user:"+uid, name, "", core.BillingUnknown)
	} else {
		r.SetAccount("", firstNonEmpty(name, "LongCat (web session)"), "", core.BillingUnknown)
	}

	var total, used float64
	haveTotal := false
	if summary, err := request("/api/pay/quota/metering/token-packs/summary", true); err == nil {
		lot := apikit.Obj(summary["currentLot"])
		if strings.EqualFold(apikit.Str(lot["status"]), "ACTIVE") {
			if t, ok := apikit.Num(lot["totalToken"]); ok && t > 0 {
				total, haveTotal = t, true
				used, _ = apikit.Num(lot["consumedToken"])
			}
		}
	} else if _, exp := err.(errExpired); exp {
		return err
	}
	if !haveTotal {
		payload, err := request("/api/lc-platform/v1/tokenUsage", false)
		if err != nil {
			return err
		}
		usage := apikit.Obj(payload["usage"])
		if usage == nil {
			usage = payload
		}
		t, ok := apikit.Num(usage["totalToken"])
		if !ok {
			return fmt.Errorf("longcat: tokenUsage was missing totalToken")
		}
		total, haveTotal = t, true
		if u, ok := apikit.Num(usage["usedToken"]); ok {
			used = u
		} else if avail, ok := apikit.Num(usage["availableToken"]); ok {
			used = t - avail
		}
	}
	if haveTotal && total > 0 {
		r.Window("token_pack", "Token pack", max(0, used), total, "tokens", nil)
	}

	if fuel, err := request("/api/lc-platform/v1/pending-fuel-packages", false); err == nil {
		fuelTotal, hasFuel := apikit.Num(fuel["totalQuota"])
		remaining, sawRemaining := 0.0, false
		var reset *time.Time
		for _, it := range apikit.Arr(fuel["list"]) {
			pk := apikit.Obj(it)
			if a, ok := apikit.Num(pk["availableToken"]); ok {
				remaining += a
				sawRemaining = true
			}
			if t := expiry(pk["expireTime"]); t != nil && (reset == nil || t.Before(*reset)) {
				reset = t
			}
		}
		if !sawRemaining {
			remaining = fuelTotal
		}
		if hasFuel && fuelTotal > 0 {
			r.Window("fuel_pack", "Fuel pack", max(0, fuelTotal-remaining), fuelTotal, "tokens", reset)
		}
	}
	return nil
}

func expiry(v any) *time.Time {
	if n, ok := apikit.Num(v); ok && n > 1e9 {
		t := apikit.UnixTime(n)
		return &t
	}
	if s, ok := v.(string); ok {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local); err == nil {
			t = t.UTC()
			return &t
		}
		return apikit.ParseTimePtr(s)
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
