// Package venice ports CodexBar's Venice provider (Resources/Plugins/venice.js):
// USD / DIEM balances from api.venice.ai/api/v1/billing/balance.
package venice

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "venice"

var balanceURL = "https://api.venice.ai/api/v1/billing/balance"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Venice",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"VENICE_API_KEY", "VENICE_KEY"},
			DefaultOn:   true,
			Description: "Venice API USD and DIEM balances",
			Docs:        "tally keys set venice (Venice API key)",
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Venice", apikit.Bearer(key))
	resp, err := c.Get(ctx, balanceURL, nil)
	if err != nil {
		return err
	}
	v, err := resp.Any()
	m := apikit.Obj(v)
	if err != nil || m == nil {
		return fmt.Errorf("venice: expected an object")
	}
	canConsume, ok := m["canConsume"].(bool)
	balances := apikit.Obj(m["balances"])
	if !ok || balances == nil {
		return fmt.Errorf("venice: unexpected balance response")
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	currency := strings.ToUpper(apikit.Str(m["consumptionCurrency"]))
	diem, hasDiem := apikit.Num(balances["diem"])
	usd, hasUSD := apikit.Num(balances["usd"])
	alloc, hasAlloc := apikit.Num(m["diemEpochAllocation"])

	if hasUSD {
		label := "USD balance"
		if !canConsume {
			label += " — unavailable for API calls"
		}
		r.Balance("credits", label, usd, "usd")
	}
	if hasDiem {
		if currency != "USD" && hasAlloc && alloc > 0 {
			r.Window("diem_epoch", "DIEM epoch allocation", alloc-diem, alloc, "credits", nil)
		} else {
			r.Balance("diem", "DIEM balance", diem, "credits")
		}
	}
	if !hasUSD && !hasDiem {
		return fmt.Errorf("venice: no balance in response")
	}
	return nil
}
