// Package abacus ports CodexBar's Abacus AI plugin (browser-session only):
// GET apps.abacus.ai/api/_getOrganizationComputePoints + POST /api/_getBillingInfo.
package abacus

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://apps.abacus.ai"

// Provider is the registered Abacus AI provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "abacus", Name: "Abacus AI", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "Abacus AI (ChatLLM) monthly compute-point credits",
		Docs:        gatewaykit.CookieDocs("abacus", "apps.abacus.ai"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var authRe = regexp.MustCompile(`expired|session|login|authenticate|unauthorized|unauthenticated|forbidden`)

type envelope struct {
	Success bool            `json:"success"`
	Error   string          `json:"error"`
	Result  json.RawMessage `json:"result"`
}

func call(ctx context.Context, c *gatewaykit.Client, method, url string, out any) error {
	var body any
	if method == "POST" {
		body = map[string]any{}
	}
	resp, err := c.Do(ctx, method, url, body, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	var e envelope
	if err := c.Decode(resp, &e); err != nil {
		return err
	}
	if !e.Success || len(e.Result) == 0 || e.Result[0] != '{' {
		if authRe.MatchString(strings.ToLower(e.Error)) {
			return fmt.Errorf("Abacus AI: session expired — paste a fresh Cookie header")
		}
		return fmt.Errorf("Abacus AI: request failed")
	}
	return json.Unmarshal(e.Result, out)
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "abacus", "apps.abacus.ai")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Abacus AI", map[string]string{"Cookie": cookie})
	var pts struct {
		TotalComputePoints *gatewaykit.Num `json:"totalComputePoints"`
		ComputePointsLeft  *gatewaykit.Num `json:"computePointsLeft"`
	}
	if err := call(ctx, c, "GET", base+"/api/_getOrganizationComputePoints", &pts); err != nil {
		r.SetAccount("abacus:browser-session", "Abacus AI (browser session)", "", core.BillingSubscription)
		return err
	}
	var bill struct {
		NextBillingDate string `json:"nextBillingDate"`
		CurrentTier     string `json:"currentTier"`
	}
	_ = call(ctx, c, "POST", base+"/api/_getBillingInfo", &bill) // optional
	r.SetAccount("abacus:browser-session", "Abacus AI (browser session)", bill.CurrentTier, core.BillingSubscription)
	if pts.TotalComputePoints == nil || pts.ComputePointsLeft == nil {
		return fmt.Errorf("Abacus AI: missing credit fields in compute points response")
	}
	total := pts.TotalComputePoints.F()
	r.Window("monthly", "Compute points", total-pts.ComputePointsLeft.F(), total, "credits", gatewaykit.ParseTimePtr(bill.NextBillingDate))
	return nil
}
