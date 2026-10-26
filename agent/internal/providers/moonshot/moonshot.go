// Package moonshot ports CodexBar's Moonshot / Kimi Open Platform provider
// (Resources/Plugins/moonshot.js): account balance from /v1/users/me/balance on
// api.moonshot.ai (international, USD) or api.moonshot.cn (China, CNY).
package moonshot

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "moonshot"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Moonshot / Kimi Open Platform",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"MOONSHOT_API_KEY", "MOONSHOT_KEY"},
			DefaultOn:   true,
			Description: "Moonshot (Kimi Open Platform) API balance",
			Docs:        "tally keys set moonshot; region option/MOONSHOT_REGION = international (default) | china",
		},
		Fetch: fetch,
	})
}

func origin(env *core.Env) string {
	switch strings.ToLower(apikit.Setting(env, "region", "MOONSHOT_REGION")) {
	case "china", "cn":
		return "https://api.moonshot.cn"
	}
	return "https://api.moonshot.ai"
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	base := origin(env)
	c := apikit.NewClient(env, "Moonshot", apikit.Bearer(key))
	var resp struct {
		Code   *int   `json:"code"`
		Scode  string `json:"scode"`
		Status *bool  `json:"status"`
		Data   *struct {
			AvailableBalance *float64 `json:"available_balance"`
			VoucherBalance   *float64 `json:"voucher_balance"`
			CashBalance      *float64 `json:"cash_balance"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, base+"/v1/users/me/balance", nil, &resp); err != nil {
		return err
	}
	if resp.Code == nil || resp.Status == nil || resp.Data == nil || resp.Data.AvailableBalance == nil || resp.Data.CashBalance == nil {
		return fmt.Errorf("moonshot: unexpected balance response")
	}
	if *resp.Code != 0 || !*resp.Status {
		return fmt.Errorf("moonshot: API error code %d (%s)", *resp.Code, resp.Scode)
	}
	currency := "USD"
	if strings.HasSuffix(base, ".cn") {
		currency = "CNY"
	}
	r.SetKeyAccount(key, "", core.BillingAPI)
	label := "Balance"
	if cash := *resp.Data.CashBalance; cash < 0 {
		label = fmt.Sprintf("Balance (%s in deficit)", apikit.Money(-cash, currency))
	} else if resp.Data.VoucherBalance != nil && *resp.Data.VoucherBalance > 0 {
		label = fmt.Sprintf("Balance (cash %s / voucher %s)", apikit.Money(cash, currency), apikit.Money(*resp.Data.VoucherBalance, currency))
	}
	r.BalanceMoney("credits", label, *resp.Data.AvailableBalance, currency)
	return nil
}
