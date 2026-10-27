// Package chatbox ports CodexBar's Chatbox AI plugin:
// GET api.chatboxai.app/api/license/detail/realtime (license-key token quotas).
package chatbox

import (
	"context"
	"fmt"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.chatboxai.app"

// Provider is the registered Chatbox AI provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "chatbox", Name: "Chatbox AI", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"CHATBOX_LICENSE_KEY"}, DefaultOn: true,
		Description: "Chatbox AI license token / top-up / image quotas",
		Docs:        "Chatbox AI license key (`tally keys set chatbox` or CHATBOX_LICENSE_KEY)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type pool struct {
	Type       string          `json:"type"`
	TokenUsage *gatewaykit.Num `json:"token_usage"`
	TokenLimit *gatewaykit.Num `json:"token_limit"`
	ExpiresAt  string          `json:"expires_at"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "chatbox")
	if err != nil {
		return err
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return fmt.Errorf("chatbox: license key is invalid")
	}
	c := gatewaykit.NewClient(env, "Chatbox AI", map[string]string{"Authorization": key, "Cache-Control": "no-store"})
	var root struct {
		Error any `json:"error"`
		Data  *struct {
			Name                 string          `json:"name"`
			Status               string          `json:"status"`
			UnifiedTokenUsage    *gatewaykit.Num `json:"unified_token_usage"`
			UnifiedTokenLimit    *gatewaykit.Num `json:"unified_token_limit"`
			Details              []pool          `json:"unified_token_usage_details"`
			ExpansionPackUsage   *gatewaykit.Num `json:"expansion_pack_usage"`
			ExpansionPackLimit   *gatewaykit.Num `json:"expansion_pack_limit"`
			ImageUsedCount       *gatewaykit.Num `json:"image_used_count"`
			ImageTotalQuota      *gatewaykit.Num `json:"image_total_quota"`
			TokenExpireTime      string          `json:"token_expire_time"`
			ExpiresAt            string          `json:"expires_at"`
			TokenNextRefreshTime string          `json:"token_next_refresh_time"`
		} `json:"data"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	if err := c.GetJSON(ctx, base+"/api/license/detail/realtime", nil, &root); err != nil {
		r.SetKeyAccount(key, "", core.BillingSubscription)
		return err
	}
	d := root.Data
	if d == nil || (root.Error != nil && root.Error != false && root.Error != "") {
		r.SetKeyAccount(key, "", core.BillingSubscription)
		return fmt.Errorf("Chatbox AI: unrecognized response")
	}
	r.SetKeyAccount(key, d.Name, core.BillingSubscription)
	now := r.Now()
	expires := gatewaykit.ParseTimePtr(gatewaykit.FirstNonEmpty(d.TokenExpireTime, d.ExpiresAt))
	usable := (d.Status == "" || d.Status == "active") && (expires == nil || expires.After(now))
	var plan *pool
	for i := range d.Details {
		if d.Details[i].Type == "plan" {
			plan = &d.Details[i]
		}
	}
	if plan != nil && plan.TokenLimit.F() > 0 && usable {
		var reset = gatewaykit.ParseTimePtr(d.TokenNextRefreshTime)
		if reset != nil && (!reset.After(now) || (expires != nil && !reset.Before(*expires))) {
			reset = nil
		}
		r.Window("monthly", "Plan tokens", plan.TokenUsage.F(), plan.TokenLimit.F(), "tokens", reset)
	} else if plan == nil && d.UnifiedTokenLimit.F() > 0 {
		r.Window("quota", "Token quota", d.UnifiedTokenUsage.F(), d.UnifiedTokenLimit.F(), "tokens", nil)
	}
	if d.ExpansionPackLimit.F() > 0 {
		r.Window("topup", "Top-up credits", d.ExpansionPackUsage.F(), d.ExpansionPackLimit.F(), "tokens", nil)
	}
	if d.ImageTotalQuota.F() > 0 {
		r.Window("images", "Image generation", d.ImageUsedCount.F(), d.ImageTotalQuota.F(), "requests", nil)
	}
	return nil
}
