// Package lithosai ports CodexBar's LithosAI plugin (browser-session only):
// console /api/me → /api/billing (balance) → /api/billing/spend (daily spend).
package lithosai

import (
	"context"
	"fmt"
	"regexp"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://console.lithosai.cloud"

// Provider is the registered LithosAI provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "lithosai", Name: "LithosAI", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "LithosAI prepaid balance and daily spend",
		Docs:        gatewaykit.CookieDocs("lithosai", "console.lithosai.cloud (needs __Host-console_session and __Host-console_csrf)"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var orgRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "lithosai", "console.lithosai.cloud")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	h := map[string]string{"Cookie": cookie}
	if csrf := gatewaykit.CookieValue(cookie, "__Host-console_csrf"); csrf != "" {
		h["X-Console-Csrf"] = csrf
	}
	c := gatewaykit.NewClient(env, "LithosAI", h)
	var me struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
		ActiveOrganization struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"activeOrganization"`
	}
	if err := c.GetJSON(ctx, base+"/api/me", nil, &me); err != nil {
		r.SetAccount("lithosai:browser-session", "LithosAI (browser session)", "", core.BillingAPI)
		return err
	}
	org := me.ActiveOrganization.ID
	if !orgRe.MatchString(org) {
		r.SetAccount("lithosai:browser-session", "LithosAI (browser session)", "", core.BillingAPI)
		return fmt.Errorf("LithosAI: missing active organization")
	}
	label := gatewaykit.FirstNonEmpty(me.User.Email, me.ActiveOrganization.Name, org)
	if me.User.Email != "" && me.ActiveOrganization.Name != "" {
		label = me.User.Email + " · " + me.ActiveOrganization.Name
	}
	r.SetAccount("lithosai:org:"+org, label, "", core.BillingAPI)
	c.Headers["X-Organization-Id"] = org
	var bill struct {
		BalanceNanos *gatewaykit.Num `json:"balanceNanos"`
	}
	if err := c.GetJSON(ctx, base+"/api/billing", nil, &bill); err != nil {
		return err
	}
	if bill.BalanceNanos == nil {
		return fmt.Errorf("LithosAI: missing balance")
	}
	r.Balance("credits", "Prepaid balance", bill.BalanceNanos.F()/1e9, "usd")
	now := r.Now()
	end := now.Format("2006-01-02")
	start := gatewaykit.MonthStart(now).Format("2006-01-02")
	var spend struct {
		Days []struct {
			Day   string          `json:"day"`
			Nanos *gatewaykit.Num `json:"nanos"`
		} `json:"days"`
	}
	if err := c.GetJSON(ctx, base+"/api/billing/spend?start="+start+"&end="+end, nil, &spend); err != nil {
		if env != nil && env.Logf != nil {
			env.Logf("lithosai: spend unavailable: %v", err)
		}
		return nil
	}
	for _, d := range spend.Days {
		t, ok := gatewaykit.ParseTime(d.Day)
		if !ok || d.Nanos.F() < 0 {
			continue
		}
		r.Event("", t, core.Tokens{}, 0, d.Nanos.F()/1e9, core.SourceBillingAPI)
	}
	return nil
}
