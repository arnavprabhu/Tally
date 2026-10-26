// Package notion reports Notion AI Rolling (6-hour) and Monthly usage allowances from
// Notion's internal /api/v3 endpoints (getSpaces + getCreditRateLimitStatus), with the
// token_v2 session cookie (`tally keys set notion` with the bare token_v2 value, a Cookie
// header, or a cURL capture). Optional option workspace pins a workspace id.
// Allowances exist only on Business/Enterprise workspaces.
// Port of CodexBar Resources/Plugins/notion.js.
package notion

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "notion"

var origin = "https://app.notion.com"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Notion AI",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "Notion AI rolling (6h) and monthly credit allowance (Business/Enterprise)",
			Docs:        "app.notion.com → DevTools → copy the token_v2 cookie (or Cookie header): `tally keys set notion`; optional option workspace",
		},
		CollectFn: collect,
	})
}

func unwrap(v any) map[string]any {
	outer := idekit.Obj(v)
	inner := idekit.Obj(outer["value"])
	if in2 := idekit.Obj(inner["value"]); in2 != nil {
		return in2
	}
	if inner != nil {
		return inner
	}
	return outer
}

func norm(s string) string { return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", "")) }

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.CookieHeader(idekit.Key(env), "token_v2")
	if idekit.CookieValue(cookie, "token_v2") == "" {
		return nil, idekit.Errf(id, "%v (need the token_v2 cookie)", idekit.ErrNoCredential)
	}
	h := map[string]string{
		"Cookie": cookie, "Origin": origin, "Referer": origin + "/", "User-Agent": idekit.BrowserUA,
		"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin",
	}
	post := func(endpoint string, body any) (map[string]any, error) {
		var out map[string]any
		err := idekit.JSON(ctx, env, idekit.Request{Method: "POST", URL: origin + "/api/v3/" + endpoint, Header: h, Body: body}, &out)
		return out, err
	}
	spaces, err := post("getSpaces", map[string]any{})
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	ws, userID, email, err := pickWorkspace(spaces, idekit.Opt(env, "workspace"))
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	usage, err := post("getCreditRateLimitStatus", map[string]any{"spaceId": idekit.Str(ws["id"])})
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parseUsage(usage, ws, userID, email, idekit.Now(env))
}

type workspace = map[string]any

func pickWorkspace(spaces map[string]any, preferred string) (workspace, string, string, error) {
	var ids []string
	for k, v := range spaces {
		if u := unwrap(idekit.Obj(idekit.Obj(v)["notion_user"])[k]); u != nil && idekit.Str(u["id"]) == k {
			ids = append(ids, k)
		}
	}
	userID := ""
	switch {
	case len(ids) == 1:
		userID = ids[0]
	case len(ids) == 0 && len(spaces) == 1:
		for k := range spaces {
			userID = k
		}
	default:
		return nil, "", "", errf("getSpaces did not identify a single user")
	}
	container := idekit.Obj(spaces[userID])
	users := idekit.Obj(container["notion_user"])
	email := idekit.Str(unwrap(users[userID])["email"])
	records := idekit.Obj(container["space"])
	keys := make([]string, 0, len(records))
	for k := range records {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var list []workspace
	for _, k := range keys {
		r := unwrap(records[k])
		if r == nil {
			continue
		}
		w := workspace{}
		for kk, vv := range r {
			w[kk] = vv
		}
		if idekit.Str(w["id"]) == "" {
			w["id"] = k
		}
		list = append(list, w)
	}
	if p := norm(preferred); p != "" {
		for _, w := range list {
			if norm(idekit.Str(w["id"])) == p {
				return w, userID, email, nil
			}
		}
	}
	for _, w := range list {
		t := strings.ToLower(idekit.Str(w["subscription_tier"]))
		if t == "business" || t == "enterprise" {
			return w, userID, email, nil
		}
	}
	if len(list) > 0 {
		return list[0], userID, email, nil
	}
	return nil, "", "", errf("no Notion workspace found")
}

type simpleErr string

func (e simpleErr) Error() string { return string(e) }
func errf(s string) error         { return simpleErr(s) }

func parseUsage(usage map[string]any, ws workspace, userID, email string, now time.Time) (*core.Result, error) {
	if strings.EqualFold(idekit.Str(usage["status"]), "not_applicable") {
		return nil, idekit.Errf(id, "Notion AI allowance not tracked for this workspace (Business/Enterprise only)")
	}
	if usage["window"] == nil && usage["billingPeriodWindow"] == nil {
		return nil, idekit.Errf(id, "getCreditRateLimitStatus returned no usage windows")
	}
	tier := idekit.Str(ws["subscription_tier"])
	b := idekit.NewBuilder(id).Account(userID, email, idekit.TitleCase(tier), core.BillingSubscription, nil)
	if w := idekit.Obj(usage["window"]); w != nil {
		used, ok1 := idekit.Num(w["used"])
		limit, ok2 := idekit.Num(w["limit"])
		if ok1 && ok2 && limit > 0 {
			var reset *time.Time
			if s, ok := idekit.Num(usage["resetsInSeconds"]); ok && s >= 0 {
				t := now.Add(time.Duration(s) * time.Second)
				reset = &t
			}
			b.Amount("session", "Rolling window", "credits", used, limit, reset)
		}
	}
	if w := idekit.Obj(usage["billingPeriodWindow"]); w != nil {
		used, ok1 := idekit.Num(w["used"])
		limit, ok2 := idekit.Num(w["limit"])
		if ok1 && ok2 && limit > 0 {
			var reset *time.Time
			if end, ok := idekit.Num(w["periodEndMs"]); ok && end > 0 {
				reset = idekit.TimePtr(idekit.UnixTime(end))
			}
			b.Amount("monthly", "Monthly allowance", "credits", used, limit, reset)
		}
	}
	return b.Result(), nil
}
