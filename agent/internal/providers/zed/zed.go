// Package zed reports Zed plan, edit-prediction quota and (browser session) token
// spend from Zed's cloud API. Credentials:
//   - `tally keys set zed` with "<user_id> <access_token>" (the editor credential Zed
//     keeps in the Keychain under https://zed.dev), or a zed.dev Cookie header
//     (zed.session=…) for the billing endpoint;
//   - otherwise, only in an interactive `tally sync` on macOS, the editor credential is
//     read from the Keychain (may prompt once; disable with option keychain=off).
//
// Port of CodexBar Providers/Zed + Resources/Plugins/zed.js.
package zed

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "zed"

var (
	usersMeURL  = "https://cloud.zed.dev/client/users/me"
	billingURL  = "https://cloud.zed.dev/frontend/billing/usage"
	keychainURL = "https://zed.dev"
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Zed",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			DefaultOn:   true,
			Description: "Zed plan, edit-prediction quota and token spend",
			Docs:        "`tally keys set zed` with \"<user_id> <access_token>\" or a zed.dev Cookie header; interactive `tally sync` can read the editor login from the Keychain",
		},
		DetectFn: func(env *core.Env) bool {
			return idekit.HasKey(env) || (idekit.KeychainAllowed(env) && installed(env))
		},
		CollectFn: collect,
	})
}

func installed(env *core.Env) bool {
	return idekit.AnyExists("/Applications/Zed.app", filepath.Join(idekit.Home(env), ".config", "zed"))
}

var editorCredRE = regexp.MustCompile(`^(\d+)\s+(\S+)$`)

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	switch {
	case raw != "" && editorCredRE.MatchString(raw):
		return fetchEditor(ctx, env, raw)
	case raw != "":
		return fetchBilling(ctx, env, idekit.CookieHeader(raw, "zed.session"))
	}
	acct, tok, err := idekit.KeychainItem(ctx, env, "internet", keychainURL, "")
	if err != nil || acct == "" || tok == "" {
		if err == nil {
			err = idekit.ErrNoCredential
		}
		return nil, idekit.Errf(id, "no Zed credential (%v); `tally keys set zed` with \"<user_id> <access_token>\"", err)
	}
	return fetchEditor(ctx, env, acct+" "+tok)
}

func fetchEditor(ctx context.Context, env *core.Env, auth string) (*core.Result, error) {
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: usersMeURL, Header: map[string]string{"Authorization": auth}}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parseEditor(root)
}

func fetchBilling(ctx context.Context, env *core.Env, cookie string) (*core.Result, error) {
	var root map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: billingURL, Header: map[string]string{"Cookie": cookie}}, &root); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parseBilling(root)
}

// Public list prices (USD/month).
var planPrices = map[string]float64{"zed_pro": 10, "pro": 10}

func account(b *idekit.Builder, rawID, label, plan string) {
	billing := core.BillingSubscription
	switch p := strings.ToLower(plan); {
	case p == "" || strings.Contains(p, "trial"):
		billing = core.BillingUnknown
	case strings.Contains(p, "free"):
		billing = core.BillingFree
	}
	b.Account(rawID, label, idekit.TitleCase(plan), billing, idekit.Price(planPrices[strings.ToLower(plan)]))
}

func predictions(b *idekit.Builder, usage map[string]any, resetEnd any) error {
	pred := idekit.Obj(usage["edit_predictions"])
	if pred == nil {
		return fmt.Errorf("missing edit_predictions")
	}
	used, ok := idekit.Num(pred["used"])
	if !ok {
		return fmt.Errorf("missing edit_predictions.used")
	}
	var limit float64
	unlimited := false
	switch l := pred["limit"].(type) {
	case string:
		unlimited = l == "unlimited"
	case nil:
		unlimited = true
	case map[string]any:
		limit, _ = idekit.Num(l["limited"])
		if l["unlimited"] != nil {
			unlimited = true
		}
	default:
		limit, _ = idekit.Num(l)
	}
	reset := idekit.TimeP(resetEnd)
	if unlimited || limit <= 0 {
		b.Counter("edit_predictions", "Edit predictions", "requests", used, reset)
	} else {
		b.Amount("edit_predictions", "Edit predictions", "requests", used, limit, reset)
	}
	return nil
}

func parseEditor(root map[string]any) (*core.Result, error) {
	user := idekit.Obj(root["user"])
	plan := idekit.Obj(root["plan"])
	if user == nil || plan == nil {
		return nil, idekit.Errf(id, "unexpected users/me response")
	}
	b := idekit.NewBuilder(id)
	uid := ""
	if n, ok := idekit.Num(user["id"]); ok {
		uid = fmt.Sprintf("zed:%d", int64(n))
	}
	account(b, uid, idekit.Str(user["github_login"]), idekit.Str(plan["plan_v3"]))
	var end any
	if sp := idekit.Obj(plan["subscription_period"]); sp != nil {
		end = sp["ended_at"]
	}
	if usage := idekit.Obj(plan["usage"]); usage != nil {
		if err := predictions(b, usage, end); err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
	}
	return b.Result(), nil
}

func parseBilling(root map[string]any) (*core.Result, error) {
	usage := idekit.Obj(root["current_usage"])
	if usage == nil {
		return nil, idekit.Errf(id, "unexpected billing response")
	}
	b := idekit.NewBuilder(id)
	account(b, "", "", idekit.Str(root["plan"]))
	if err := predictions(b, usage, nil); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	if spend := idekit.Obj(usage["token_spend"]); spend != nil {
		cents, ok := idekit.Num(spend["spend_in_cents"])
		if ok {
			if lim, ok := idekit.Num(spend["limit_in_cents"]); ok {
				b.Amount("token_spend", "Token spend", "usd", cents/100, lim/100, nil)
			} else {
				b.Counter("token_spend", "Token spend", "usd", cents/100, nil)
			}
		}
	}
	return b.Result(), nil
}
