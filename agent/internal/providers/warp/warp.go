// Package warp reports Warp AI monthly credit usage and add-on credits from Warp's
// GraphQL API using a Warp API key (`tally keys set warp` or WARP_API_KEY).
// Port of CodexBar Providers/Warp.
package warp

import (
	"context"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "warp"

var apiURL = "https://app.warp.dev/graphql/v2?op=GetRequestLimitInfo"

const query = `query GetRequestLimitInfo($requestContext: RequestContext!) {
  user(requestContext: $requestContext) {
    __typename
    ... on UserOutput {
      user {
        requestLimitInfo { isUnlimited nextRefreshTime requestLimit requestsUsedSinceLastRefresh }
        bonusGrants { requestCreditsGranted requestCreditsRemaining expiration }
        workspaces { bonusGrantsInfo { grants { requestCreditsGranted requestCreditsRemaining expiration } } }
      }
    }
  }
}`

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Warp",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"WARP_API_KEY", "WARP_TOKEN"},
			Description: "Warp AI monthly credits and add-on credits",
			Docs:        "Warp → Settings → Platform → API Keys; `tally keys set warp` (wk-…) or WARP_API_KEY",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := idekit.Key(env)
	if key == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	osName := "macOS"
	if idekit.GOOS(env) == "linux" {
		osName = "Linux"
	}
	var root map[string]any
	err := idekit.JSON(ctx, env, idekit.Request{
		Method: "POST",
		URL:    apiURL,
		Header: map[string]string{
			"Authorization":      idekit.Bearer(key),
			"x-warp-client-id":   "warp-app",
			"x-warp-os-category": osName,
			"x-warp-os-name":     osName,
			"User-Agent":         "Warp/1.0", // the edge limiter 429s other UAs
		},
		Body: map[string]any{
			"query":         query,
			"operationName": "GetRequestLimitInfo",
			"variables": map[string]any{"requestContext": map[string]any{
				"clientContext": map[string]any{},
				"osContext":     map[string]any{"category": osName, "name": osName, "version": "0.0.0"},
			}},
		},
	}, &root)
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root, key)
}

func parse(root map[string]any, key string) (*core.Result, error) {
	if errs := idekit.Arr(root["errors"]); len(errs) > 0 {
		var msgs []string
		for _, e := range errs {
			if m := idekit.Str(idekit.Get(e, "message")); m != "" {
				msgs = append(msgs, m)
			}
		}
		return nil, idekit.Errf(id, "GraphQL error: %s", strings.Join(msgs, " | "))
	}
	user := idekit.Obj(idekit.Get(root, "data", "user", "user"))
	info := idekit.Obj(user["requestLimitInfo"])
	if info == nil {
		return nil, idekit.Errf(id, "missing requestLimitInfo")
	}
	// The query returns no account identity; key the account by the (hashed) API key
	// like apikit.SetKeyAccount so different keys don't merge into one row.
	acct, label := "", ""
	if k := strings.TrimSpace(key); k != "" {
		acct, label = id+":key:"+k, "key "+apikit.MaskKey(k)
	}
	b := idekit.NewBuilder(id).Account(acct, label, "", core.BillingUnknown, nil)
	used := idekit.NumOr(info["requestsUsedSinceLastRefresh"], 0)
	limit := idekit.NumOr(info["requestLimit"], 0)
	reset := idekit.TimeP(info["nextRefreshTime"])
	if idekit.Bool(info["isUnlimited"]) {
		b.Counter("monthly", "Credits (unlimited)", "credits", used, nil)
	} else {
		b.Amount("monthly", "Monthly credits", "credits", used, limit, reset)
	}
	var grants []any
	grants = append(grants, idekit.Arr(user["bonusGrants"])...)
	for _, w := range idekit.Arr(user["workspaces"]) {
		grants = append(grants, idekit.Arr(idekit.Get(w, "bonusGrantsInfo", "grants"))...)
	}
	var granted, remaining float64
	for _, g := range grants {
		m := idekit.Obj(g)
		granted += idekit.NumOr(m["requestCreditsGranted"], 0)
		remaining += idekit.NumOr(m["requestCreditsRemaining"], 0)
	}
	if granted > 0 || remaining > 0 {
		b.Amount("addon_credits", "Add-on credits", "credits", granted-remaining, granted, nil)
	}
	return b.Result(), nil
}
