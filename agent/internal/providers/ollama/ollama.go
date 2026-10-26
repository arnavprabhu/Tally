// Package ollama ports CodexBar's Ollama provider (Resources/Plugins/ollama-api.js):
// Ollama Cloud credit balance and monthly included credits from
// https://ollama.com/api/balance (OLLAMA_API_KEY). A local Ollama server
// (localhost:11434) has no cost or quota data, so it is not tracked.
package ollama

import (
	"context"
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "ollama"

var balanceURL = "https://ollama.com/api/balance"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Ollama Cloud",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"OLLAMA_API_KEY", "OLLAMA_KEY"},
			DefaultOn:   true,
			Description: "Ollama Cloud credit balance and monthly included credits",
			Docs:        "tally keys set ollama (key from ollama.com/settings/keys)",
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Ollama", apikit.Bearer(key))
	resp, err := c.Get(ctx, balanceURL, nil)
	if err != nil {
		return err
	}
	v, err := resp.Any()
	m := apikit.Obj(v)
	if err != nil || m == nil {
		return fmt.Errorf("ollama: unrecognized credit balance response")
	}
	r.SetKeyAccount(key, "", core.BillingUnknown)
	found := false
	if p := apikit.Obj(m["purchased"]); p != nil {
		if b, ok := apikit.Num(p["balance_usd"]); ok {
			r.Balance("credits", "Credit balance", b, "usd")
			found = true
		}
	}
	if inc := apikit.Obj(m["included"]); inc != nil {
		allowance, ok1 := apikit.Num(inc["allowance_usd"])
		balance, ok2 := apikit.Num(inc["balance_usd"])
		if ok1 && ok2 && allowance >= 0 {
			used := allowance - balance
			if used < 0 {
				used = 0
			}
			resets := apikit.ParseTimePtr(apikit.Str(apikit.Path(inc, "period", "until")))
			if allowance > 0 {
				r.Window("monthly", "Monthly included credits", used, allowance, "usd", resets)
				r.Account.BillingMode = core.BillingSubscription
			}
			found = true
		}
	}
	if !found {
		return fmt.Errorf("ollama: unrecognized credit balance response")
	}
	return nil
}
