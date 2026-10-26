// Package hyper reports Charm Hyper Hypercredit balance. With an API key
// (`tally keys set hyper` or HYPER_API_KEY) it calls GET /v1/credits; when the stored
// credential is a hyper.charm.land Cookie header it reads the team dashboard instead.
// Port of CodexBar Resources/Plugins/hyper.js.
package hyper

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "hyper"

var origin = "https://hyper.charm.land"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Charm Hyper",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"HYPER_API_KEY"},
			Description: "Charm Hyper Hypercredit balance",
			Docs:        "`tally keys set hyper` with an API key (or HYPER_API_KEY), or a hyper.charm.land Cookie header",
		},
		CollectFn: collect,
	})
}

var (
	teamRE    = regexp.MustCompile(`/teams/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	balanceRE = regexp.MustCompile(`Hypercredits Available[\s\S]{0,400}?text-5xl font-bold">\s*([0-9][0-9,]*(?:\.[0-9]+)?)\s*<`)
)

// parseDashboard extracts the balance from the dashboard HTML.
func parseDashboard(html string) (float64, bool) {
	m := balanceRE.FindStringSubmatch(html)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	return v, err == nil
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := idekit.Key(env)
	if raw == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	var balance float64
	if idekit.LooksLikeCookie(raw) {
		resp, err := idekit.Do(ctx, env, idekit.Request{URL: origin + "/", Header: map[string]string{
			"Cookie": idekit.CookieHeader(raw, ""), "Accept": "text/html", "User-Agent": idekit.BrowserUA,
		}})
		if err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
		if resp.Status != 200 || !(teamRE.MatchString(resp.URL) || teamRE.Match(resp.Body)) {
			return nil, idekit.Errf(id, "session expired (HTTP %d); paste a fresh Cookie header", resp.Status)
		}
		v, ok := parseDashboard(string(resp.Body))
		if !ok {
			return nil, idekit.Errf(id, "could not find the Hypercredit balance on the dashboard")
		}
		balance = v
	} else {
		var body struct {
			Balance *float64 `json:"balance"`
		}
		if err := idekit.JSON(ctx, env, idekit.Request{URL: origin + "/v1/credits", Header: map[string]string{"Authorization": idekit.Bearer(raw)}}, &body); err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
		if body.Balance == nil || *body.Balance < 0 {
			return nil, idekit.Errf(id, "balance must be a non-negative number")
		}
		balance = *body.Balance
	}
	b := idekit.NewBuilder(id).Account("", "", "", core.BillingAPI, nil)
	b.Balance("credits", "Hypercredits", "credits", balance, nil)
	return b.Result(), nil
}
