// Package workbuddy reports WorkBuddy (Tencent, workbuddy.cn) monthly credits from the
// website billing API with a www.workbuddy.cn session Cookie header (`tally keys set
// workbuddy`). WorkBuddy binds sessions to the browser User-Agent, so the cookie must come
// from Google Chrome; Tally sends Chrome's reduced UA using the installed Chrome major
// version (or option chrome_major). Port of CodexBar Resources/Plugins/workbuddy.js.
package workbuddy

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "workbuddy"

var origin = "https://www.workbuddy.cn"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "WorkBuddy",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "WorkBuddy monthly credits",
			Docs:        "In Chrome, open www.workbuddy.cn/profile/plans-usage → DevTools → copy the Cookie header: `tally keys set workbuddy`",
		},
		CollectFn: collect,
	})
}

var plistVersionRE = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>(\d+)\.`)

// chromeMajor reads the installed Chrome major version (0 when unknown).
func chromeMajor(env *core.Env) int {
	if v, err := strconv.Atoi(idekit.Opt(env, "chrome_major")); err == nil && v > 1 {
		return v
	}
	for _, app := range []string{"/Applications/Google Chrome.app", filepath.Join(idekit.Home(env), "Applications", "Google Chrome.app")} {
		data, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
		if err != nil {
			continue
		}
		if m := plistVersionRE.FindSubmatch(data); m != nil {
			v, _ := strconv.Atoi(string(m[1]))
			return v
		}
	}
	return 0
}

func ua(major int) string {
	return fmt.Sprintf("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%d.0.0.0 Safari/537.36", major)
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.CookieHeader(idekit.Key(env), "")
	if cookie == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	agents := []string{""}
	if m := chromeMajor(env); m > 1 {
		agents = []string{ua(m), ua(m - 1)}
	}
	var lastErr error
	for _, agent := range agents {
		var root map[string]any
		err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: origin + "/billing/meter/get-user-resource-summary",
			Header: map[string]string{"Cookie": cookie, "Origin": origin, "Referer": origin + "/profile/plans-usage", "User-Agent": agent},
			Body:   map[string]any{}}, &root)
		if err != nil {
			lastErr = err
			if he, ok := err.(*idekit.HTTPError); ok && he.Status == 401 {
				continue
			}
			break
		}
		return parse(root)
	}
	return nil, idekit.Errf(id, "%v (cookie must come from the installed Chrome)", lastErr)
}

func amount(v any) (float64, bool) {
	f, ok := idekit.Num(v)
	return f, ok && f >= 0
}

func parse(root map[string]any) (*core.Result, error) {
	if c, _ := idekit.Num(root["code"]); c != 0 {
		return nil, idekit.Errf(id, "billing API returned code %v", root["code"])
	}
	data := idekit.Obj(root["data"])
	pkgs := idekit.Arr(data["Packages"])
	if pkgs == nil {
		return nil, idekit.Errf(id, "invalid billing response: Packages")
	}
	var total, remaining float64
	for _, p := range pkgs {
		m := idekit.Obj(p)
		if idekit.Str(m["CapacityUnit"]) != "credits" {
			continue
		}
		t, ok1 := amount(m["CycleTotalCapacity"])
		r, ok2 := amount(m["CycleRemainCapacity"])
		if !ok1 || !ok2 {
			return nil, idekit.Errf(id, "invalid package capacity")
		}
		total += t
		remaining += r
	}
	plan := idekit.Str(data["SubscriptionPackageName"])
	billing := core.BillingUnknown
	if plan != "" {
		billing = core.BillingSubscription
	}
	b := idekit.NewBuilder(id).Account("", "", plan, billing, nil)
	if total > 0 {
		b.Amount("monthly", "Credits", "credits", math.Max(0, total-remaining), total, nil)
	} else {
		b.Balance("credits", "Credits left", "credits", remaining, nil)
	}
	return b.Result(), nil
}
