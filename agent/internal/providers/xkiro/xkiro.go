// Package xkiro implements the "xkiro" provider: xKiro daily free-token allowance via
// GET https://api.xkiro.com/v1/usage (free to call) with XKIRO_API_KEY / `tally keys set xkiro`.
package xkiro

import (
	"context"
	"errors"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "xkiro"

var usageURL = "https://api.xkiro.com/v1/usage"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "xKiro",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"XKIRO_API_KEY"},
		DefaultOn:   false,
		Description: "xKiro daily free-token allowance",
		Docs:        "Set an xKiro API key: `tally keys set xkiro` or XKIRO_API_KEY",
	}
}

func (provider) Detect(env *core.Env) bool { return env.APIKey() != "" }

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := env.APIKey()
	if key == "" {
		return &core.Result{}, nil
	}
	var body map[string]any
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", usageURL, map[string]string{"Authorization": "Bearer " + key}, nil, &body); err != nil {
		if kit.IsAuthError(err) {
			return &core.Result{}, errors.New("xkiro: API key rejected")
		}
		return &core.Result{}, errors.New("xkiro: usage: " + err.Error())
	}
	return parse(body, env.Now)
}

func parse(body map[string]any, now time.Time) (*core.Result, error) {
	free := kit.Map(body["free_tokens"])
	if kit.Str(body["object"]) != "usage" || free == nil {
		return &core.Result{}, errors.New("xkiro: unrecognized usage response")
	}
	email := kit.Str(kit.Get(body, "user", "email"))
	ak := core.AccountKey(email)
	acct := core.Account{Provider: id, AccountKey: ak, Label: email, BillingMode: core.BillingUnknown}
	if body["plan"] == nil {
		acct.PlanName, acct.BillingMode = "Pay as you go", core.BillingAPI
	} else if p := kit.Str(body["plan"]); p != "" {
		acct.PlanName, acct.BillingMode = p, core.BillingSubscription
	}
	u := now.UTC()
	reset := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	used, uok := kit.Int(free["used_today"])
	limit, lok := kit.Int(free["limit_per_day"])
	remaining, rok := kit.Int(free["remaining"])
	var limits []core.Limit
	switch {
	case uok && lok:
		l := kit.AmountLimit(id, ak, "daily", "Daily free tokens", float64(used), float64(limit), "tokens", &reset)
		if limit == 0 {
			l.UsedPercent = core.F64(100)
		}
		limits = append(limits, l)
	case uok:
		limits = append(limits, core.Limit{Provider: id, AccountKey: ak, Window: "daily", Label: "Daily free tokens", Used: core.F64(float64(used)), Unit: "tokens", ResetsAt: &reset})
	case rok:
		limits = append(limits, kit.BalanceLimit(id, ak, "daily", "Daily free tokens remaining", float64(remaining), "tokens"))
	}
	return &core.Result{Accounts: []core.Account{acct}, Limits: limits}, nil
}
