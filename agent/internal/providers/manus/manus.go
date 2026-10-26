// Package manus reports Manus credit balance, monthly credits and daily refresh
// credits via POST https://api.manus.im/user.v1.UserService/GetAvailableCredits, using
// the manus.im `session_id` cookie value as a bearer token. Credential: `tally keys set
// manus` with the session_id value or a Cookie header, or MANUS_SESSION_TOKEN /
// MANUS_COOKIE. Port of CodexBar Resources/Plugins/manus.js.
package manus

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "manus"

var apiURL = "https://api.manus.im/user.v1.UserService/GetAvailableCredits"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Manus",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"MANUS_SESSION_TOKEN", "MANUS_COOKIE"},
			Description: "Manus credit balance, monthly and daily refresh credits",
			Docs:        "DevTools on manus.im → copy the session_id cookie (or the Cookie header): `tally keys set manus`",
		},
		CollectFn: collect,
	})
}

var sessionRE = regexp.MustCompile(`(?i)(?:^|;)\s*session_id\s*=\s*([^;]+)`)

func token(raw string) string {
	h := strings.TrimSpace(idekit.CookieHeader(raw, ""))
	if m := sessionRE.FindStringSubmatch(h); m != nil {
		return strings.TrimSpace(m[1])
	}
	if !strings.ContainsAny(h, "=;") {
		return h
	}
	return ""
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	if raw == "" {
		raw = os.Getenv("MANUS_COOKIE")
	}
	tok := token(raw)
	if tok == "" {
		return nil, idekit.Errf(id, "%v (need the session_id cookie)", idekit.ErrNoCredential)
	}
	var root map[string]any
	err := idekit.JSON(ctx, env, idekit.Request{
		Method: "POST", URL: apiURL, Body: map[string]any{},
		Header: map[string]string{
			"Authorization":            "Bearer " + tok,
			"Origin":                   "https://manus.im",
			"Referer":                  "https://manus.im/",
			"Connect-Protocol-Version": "1",
			"User-Agent":               idekit.BrowserUA,
		},
	}, &root)
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

var creditKeys = []string{"totalCredits", "freeCredits", "periodicCredits", "addonCredits", "refreshCredits", "maxRefreshCredits", "proMonthlyCredits", "eventCredits"}

func parse(root map[string]any) (*core.Result, error) {
	data := root
	for _, k := range []string{"data", "result", "response", "availableCredits"} {
		if m := idekit.Obj(root[k]); m != nil {
			data = m
			break
		}
	}
	has := false
	for _, k := range creditKeys {
		if _, ok := data[k]; ok {
			has = true
		}
	}
	if !has {
		return nil, idekit.Errf(id, "response missing credits fields")
	}
	n := func(k string) float64 { return idekit.NumOr(data[k], 0) }
	b := idekit.NewBuilder(id).Account("", "", "", core.BillingUnknown, nil)
	if monthly := n("proMonthlyCredits"); monthly > 0 {
		b.Amount("monthly", "Monthly credits", "credits", monthly-n("periodicCredits"), monthly, nil)
	}
	if maxR := n("maxRefreshCredits"); maxR > 0 {
		var reset *time.Time
		switch v := data["nextRefreshTime"].(type) {
		case float64: // Foundation 2001 reference epoch
			reset = idekit.TimePtr(time.Unix(int64(v)+978307200, 0).UTC())
		case string:
			reset = idekit.TimeP(v)
		}
		b.Amount("daily", "Daily refresh credits", "credits", maxR-n("refreshCredits"), maxR, reset)
	}
	b.Balance("credits", "Credit balance", "credits", n("totalCredits"), nil)
	return b.Result(), nil
}
