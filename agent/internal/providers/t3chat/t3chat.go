// Package t3chat reports T3 Chat 4-hour Base and monthly Overage usage from the
// cookie-authenticated tRPC endpoint getCustomerData. Credential: `tally keys set t3chat`
// with a t3.chat Cookie header or a full "Copy as cURL" of the getCustomerData request
// (needed when Vercel challenges bare cookies). Port of CodexBar Resources/Plugins/t3chat.js.
package t3chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "t3chat"

var origin = "https://t3.chat"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "T3 Chat",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "T3 Chat 4-hour Base and monthly Overage usage",
			Docs:        "t3.chat/settings/customization → DevTools → getCustomerData → Copy as cURL: `tally keys set t3chat`",
		},
		CollectFn: collect,
	})
}

// safe captured headers forwarded from a cURL capture
var forward = map[string]bool{"user-agent": true, "accept-language": true, "sec-ch-ua": true, "sec-ch-ua-mobile": true, "sec-ch-ua-platform": true, "x-trpc-source": true}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	cookie := idekit.CookieHeader(raw, "")
	if cookie == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	h := map[string]string{
		"Accept": "*/*", "Accept-Language": "en-US,en;q=0.9", "User-Agent": idekit.BrowserUA,
		"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin",
		"Referer": origin + "/settings/customization", "trpc-accept": "application/jsonl",
		"x-trpc-source": "web-client", "x-trpc-batch": "true",
	}
	for k, v := range idekit.CurlHeaders(raw) {
		if forward[k] {
			h[http.CanonicalHeaderKey(k)] = v
		}
	}
	h["Cookie"], h["Origin"] = cookie, origin
	input := url.QueryEscape(`{"0":{"json":{"sessionId":null},"meta":{"values":{"sessionId":["undefined"]}}}}`)
	resp, err := idekit.DoOK(ctx, env, idekit.Request{URL: origin + "/api/trpc/getCustomerData?batch=1&input=" + input, Header: h})
	if err != nil {
		if he, ok := err.(*idekit.HTTPError); ok && he.Status == 429 {
			return nil, idekit.Errf(id, "Vercel challenge (HTTP 429): paste the full browser cURL request, not just the Cookie header")
		}
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(resp.Body)
}

func find(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		_, a := x["usageFourHourPercentage"]
		_, b := x["usageMonthPercentage"]
		_, c := x["subscription"]
		_, d := x["usageBand"]
		if a || b || (c && d) {
			return x
		}
		for _, child := range x {
			if f := find(child); f != nil {
				return f
			}
		}
	case []any:
		for _, child := range x {
			if f := find(child); f != nil {
				return f
			}
		}
	}
	return nil
}

func parse(body []byte) (*core.Result, error) {
	var data map[string]any
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() && data == nil {
		var v any
		if json.Unmarshal(sc.Bytes(), &v) == nil {
			data = find(v)
		}
	}
	if data == nil {
		return nil, idekit.Errf(id, "invalid customer data")
	}
	sub := idekit.Obj(data["subscription"])
	plan := idekit.Str(sub["productName"])
	if plan == "" {
		plan = idekit.Str(data["subTier"])
	}
	plan = idekit.TitleCase(plan)
	billing := core.BillingUnknown
	var price *float64
	switch strings.ToLower(plan) {
	case "":
	case "free":
		billing = core.BillingFree
	default:
		billing = core.BillingSubscription
		if strings.Contains(strings.ToLower(plan), "pro") {
			price = idekit.Price(8)
		}
	}
	b := idekit.NewBuilder(id).Account("", "", plan, billing, price)
	base := idekit.TimeP(data["usageFourHourNextResetAt"])
	if base == nil {
		base = idekit.TimeP(data["usageWindowNextResetAt"])
	}
	b.Pct("session", "Base (4-hour)", idekit.NumOr(data["usageFourHourPercentage"], 0), base)
	month, ok := idekit.Num(data["usageMonthPercentage"])
	if !ok {
		month = idekit.NumOr(data["usagePeriodPercentage"], 0)
	}
	b.Pct("monthly", "Overage", month, idekit.TimeP(sub["currentPeriodEnd"]))
	return b.Result(), nil
}
