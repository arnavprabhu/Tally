// Package replicate ports CodexBar's Replicate plugin (browser-session only):
// /account/billing (account props) → /api/{users|organizations}/{name}/invoices
// (current monthly-usage invoice) + /unused-credit.
package replicate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://replicate.com"

// Provider is the registered Replicate provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "replicate", Name: "Replicate", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "Replicate month-to-date spend and unused credit",
		Docs:        gatewaykit.CookieDocs("replicate", "replicate.com"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var (
	scriptRe   = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	propsIDRe  = regexp.MustCompile(`(?i)\bid\s*=\s*["']react-component-props[^"']*["']`)
	jsonTypeRe = regexp.MustCompile(`(?i)\btype\s*=\s*["']application/json["']`)
)

type account struct{ kind, username string }

// findAccount BFS-walks the embedded React props for {"account":{"kind","username"}}.
func findAccount(html string) *account {
	for _, m := range scriptRe.FindAllStringSubmatch(html, -1) {
		if !propsIDRe.MatchString(m[1]) || !jsonTypeRe.MatchString(m[1]) {
			continue
		}
		var payload any
		if json.Unmarshal([]byte(strings.TrimSpace(m[2])), &payload) != nil {
			continue
		}
		queue := []any{payload}
		for i := 0; i < len(queue) && i < 4000; i++ {
			switch v := queue[i].(type) {
			case map[string]any:
				if a, ok := v["account"].(map[string]any); ok {
					kind, _ := a["kind"].(string)
					name, _ := a["username"].(string)
					if (kind == "user" || kind == "organization") && strings.TrimSpace(name) != "" {
						return &account{kind, strings.TrimSpace(name)}
					}
				}
				for _, c := range v {
					queue = append(queue, c)
				}
			case []any:
				queue = append(queue, v...)
			}
		}
	}
	return nil
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "replicate", "replicate.com")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Replicate", map[string]string{"Cookie": cookie})
	page, err := c.Get(ctx, base+"/account/billing", map[string]string{"Accept": "text/html"})
	if err != nil {
		return err
	}
	if !page.OK() {
		return &gatewaykit.StatusError{Name: "Replicate", Status: page.Status, Hint: "session expired? paste a fresh Cookie header"}
	}
	acct := findAccount(string(page.Body))
	if acct == nil {
		return fmt.Errorf("Replicate: session expired or billing page format changed — paste a fresh Cookie header")
	}
	r.SetAccount("replicate:"+acct.kind+":"+acct.username, acct.username, "", core.BillingAPI)
	kind := "users"
	if acct.kind == "organization" {
		kind = "organizations"
	}
	api := base + "/api/" + kind + "/" + url.PathEscape(acct.username)
	var inv struct {
		Invoices []struct {
			Type                       string          `json:"type"`
			EndedBefore                *string         `json:"ended_before"`
			StartedAt                  string          `json:"started_at"`
			TotalCostBeforeAdjustments *gatewaykit.Num `json:"total_cost_before_adjustments"`
		} `json:"invoices"`
	}
	if err := c.GetJSON(ctx, api+"/invoices", nil, &inv); err != nil {
		return err
	}
	now := r.Now()
	found := false
	for _, in := range inv.Invoices {
		if in.Type != "monthly-usage" {
			continue
		}
		if in.EndedBefore != nil {
			end, ok := gatewaykit.ParseTime(*in.EndedBefore)
			if !ok || !end.After(now) {
				continue
			}
		}
		if in.TotalCostBeforeAdjustments == nil {
			return fmt.Errorf("Replicate: invalid total_cost_before_adjustments")
		}
		start := gatewaykit.MonthStart(now)
		if t, ok := gatewaykit.ParseTime(in.StartedAt); ok {
			start = t
		}
		r.Event("", start, core.Tokens{}, 0, in.TotalCostBeforeAdjustments.F(), core.SourceBillingAPI)
		found = true
		break
	}
	if !found {
		return fmt.Errorf("Replicate: no current monthly-usage invoice")
	}
	var credit struct {
		UnusedCredit *gatewaykit.Num `json:"unused_credit"`
	}
	if err := c.GetJSON(ctx, api+"/unused-credit", nil, &credit); err == nil && credit.UnusedCredit != nil {
		r.Balance("credits", "Unused credit", credit.UnusedCredit.F(), "usd")
	}
	return nil
}
