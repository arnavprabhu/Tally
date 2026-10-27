// Package exa ports CodexBar's Exa plugin: Team Management API
// GET /team-management/api-keys/{id}/usage for the current UTC month.
package exa

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://admin-api.exa.ai"

// Provider is the registered Exa provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "exa", Name: "Exa", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"EXA_SERVICE_KEY"}, DefaultOn: true,
		Description: "Exa month-to-date spend for one API key",
		Docs:        "Exa Team Management API: service key (`tally keys set exa` or EXA_SERVICE_KEY) + API key ID (options.api_key_id or EXA_API_KEY_ID)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "exa")
	if err != nil {
		return err
	}
	id := gatewaykit.Setting(env, "api_key_id", "EXA_API_KEY_ID")
	r.SetAccount("exa:apikey:"+id, "API key "+id, "", core.BillingAPI)
	if id == "" || id == "." || id == ".." {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("exa: set the API key ID (options.api_key_id or EXA_API_KEY_ID); this is not the service key")
	}
	now := r.Now().Truncate(time.Second)
	start := gatewaykit.MonthStart(now)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/team-management/api-keys/%s/usage?start_date=%s&end_date=%s",
		base, url.PathEscape(id),
		url.QueryEscape(start.Format("2006-01-02T15:04:05.000Z")), url.QueryEscape(now.Format("2006-01-02T15:04:05.000Z")))
	c := gatewaykit.NewClient(env, "Exa", map[string]string{"x-api-key": key})
	var d struct {
		TotalCostUSD *gatewaykit.Num `json:"total_cost_usd"`
	}
	if err := c.GetJSON(ctx, u, nil, &d); err != nil {
		return err
	}
	if d.TotalCostUSD == nil || d.TotalCostUSD.F() < 0 {
		return fmt.Errorf("Exa: unrecognized API key usage response")
	}
	r.Event("", start, core.Tokens{}, 0, d.TotalCostUSD.F(), core.SourceBillingAPI)
	return nil
}
