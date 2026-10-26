package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const consoleBase = "https://opencode.ai"

var workspaceRe = regexp.MustCompile(`^(?:wrk_|org_)[A-Za-z0-9_-]+$`)

// fetchConsole reads OpenCode Console quota/spend with a pasted Cookie header
// (CodexBar's manual-cookie option). Endpoints mirror OpenCodeConsoleUsageFetcher.
func fetchConsole(ctx context.Context, env *core.Env, base, raw string) (core.Account, []core.Limit, error) {
	in := kit.ParseCookieInput(raw)
	cookie := in.Cookie
	if cookie == "" {
		return core.Account{}, nil, errors.New("opencode: key must be an opencode.ai Cookie header (auth=… or __Host-console_session=…)")
	}
	hdr := func(ws string) map[string]string {
		h := map[string]string{"Cookie": cookie}
		if ws != "" {
			h["x-org-id"] = ws
		}
		return h
	}
	ws := strings.TrimSpace(env.Options["workspace_id"])
	if ws == "" {
		ws = strings.TrimSpace(os.Getenv("OPENCODE_WORKSPACE_ID"))
	}
	if ws == "" {
		var orgs []map[string]any
		if err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/console/api/orgs", hdr(""), nil, &orgs); err != nil {
			return core.Account{}, nil, wrap("orgs", err)
		}
		for _, o := range orgs {
			if s := kit.Str(o["id"]); workspaceRe.MatchString(s) {
				ws = s
				break
			}
		}
		if ws == "" {
			return core.Account{}, nil, errors.New("opencode: no Console workspace found")
		}
	}
	acct := core.Account{Provider: id, AccountKey: core.AccountKey("opencode:" + ws), BillingMode: core.BillingUnknown}
	ak := acct.AccountKey

	var limits []core.Limit
	var goStatus any
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/console/api/go/status", hdr(ws), nil, &goStatus); err != nil {
		return acct, nil, wrap("go/status", err)
	}
	if access := kit.Map(kit.Get(goStatus, "access")); access != nil {
		meters := kit.Map(access["meters"])
		monthly := kit.Map(meters["month"])
		if monthly != nil && monthly["resetsAt"] == nil && access["endsAt"] != nil {
			monthly["resetsAt"] = access["endsAt"]
		}
		limits = append(limits, kit.OpenCodeGoLimits(id, ak, kit.Map(meters["fiveHour"]), kit.Map(meters["week"]), monthly, env.Now, true)...)
		if len(limits) > 0 {
			acct.PlanName = "OpenCode Go"
			acct.BillingMode = core.BillingSubscription
		}
	}

	var billing map[string]any
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/console/api/billing/status", hdr(ws), nil, &billing); err == nil {
		if kit.Str(billing["billingMode"]) == "prepaid" && kit.Str(billing["mode"]) == "pay-as-you-go" {
			if mc, ok := kit.Float(billing["balanceMicroCents"]); ok {
				limits = append(limits, kit.BalanceLimit(id, ak, "credits", "Zen balance", mc/1e8, "usd"))
			}
			if acct.BillingMode == core.BillingUnknown {
				acct.BillingMode = core.BillingAPI
				acct.PlanName = "Zen pay-as-you-go"
			}
		}
	}
	if len(limits) == 0 || acct.BillingMode == core.BillingAPI {
		var summary struct {
			Total json.RawMessage `json:"totalCostMicroCents"`
		}
		if err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/console/api/usage/summary?range=30d", hdr(ws), nil, &summary); err == nil && len(summary.Total) > 0 {
			var v any
			_ = json.Unmarshal(summary.Total, &v)
			if mc, ok := kit.Float(v); ok {
				limits = append(limits, core.Limit{Provider: id, AccountKey: ak, Window: "spend_30d", Label: "Last 30 days", Used: core.F64(mc / 1e8), Unit: "usd"})
			}
		}
	}
	return acct, limits, nil
}

func wrap(what string, err error) error {
	if kit.IsAuthError(err) {
		return errors.New("opencode: Console cookie rejected (expired?) — paste a fresh Cookie header with `tally keys set opencode`")
	}
	return errors.New("opencode: console " + what + ": " + err.Error())
}
