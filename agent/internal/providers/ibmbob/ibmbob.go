// Package ibmbob reports IBM Bob monthly Bobcoin usage per team from IBM Bob's profile
// and per-team budget APIs, with an API key (`tally keys set ibmbob` or BOBSHELL_API_KEY).
// Credentials are only sent to HTTPS hosts under bob.ibm.com.
// Port of CodexBar Providers/IBMBob.
package ibmbob

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "ibmbob"

var (
	baseURL = "https://api.us-east.bob.ibm.com"
	// allowAnyHost is for tests only (httptest servers are not under bob.ibm.com).
	allowAnyHost = false
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "IBM Bob",
			Kinds:       []core.Kind{core.KindAPIKey},
			EnvKeys:     []string{"BOBSHELL_API_KEY"},
			Description: "IBM Bob monthly Bobcoin usage per team",
			Docs:        "Create an API key in the IBM Bob portal: `tally keys set ibmbob` or BOBSHELL_API_KEY",
		},
		CollectFn: collect,
	})
}

func authValue(tok string) string {
	if idekit.IsJWT(tok) {
		return "Bearer " + tok
	}
	return "Apikey " + tok
}

func regionalBase(domain string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" || allowAnyHost {
		return baseURL, nil
	}
	host := strings.ToLower(domain)
	if !strings.HasPrefix(host, "api.") {
		host = "api." + host
	}
	u, err := url.Parse("https://" + host)
	if err != nil || u.Port() != "" || u.Path != "" || !(u.Hostname() == "bob.ibm.com" || strings.HasSuffix(u.Hostname(), ".bob.ibm.com")) {
		return "", fmt.Errorf("untrusted region host %q", host)
	}
	return "https://" + u.Hostname(), nil
}

type profile struct {
	Instances []struct {
		InstanceID   string `json:"instance_id"`
		InstanceName string `json:"instance_name"`
		Name         string `json:"name"`
		UserID       string `json:"user_id"`
		PlanName     string `json:"plan_name"`
		RefreshAt    any    `json:"refresh_at"`
		RegionDomain string `json:"region_domain"`
		Teams        []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			BudgetLimit *float64 `json:"budget_limit"`
		} `json:"teams"`
	} `json:"instances"`
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	tok := strings.Trim(idekit.Key(env), `"'`)
	if tok == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	h := map[string]string{"Authorization": authValue(tok)}
	var p profile
	if err := idekit.JSON(ctx, env, idekit.Request{URL: baseURL + "/admin/v1/profile", Header: h}, &p); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	b := idekit.NewBuilder(id)
	var plans []string
	userID := ""
	for _, in := range p.Instances {
		if in.PlanName != "" {
			plans = append(plans, in.PlanName)
		}
		if userID == "" {
			userID = in.UserID
		}
	}
	b.Account(userID, "", strings.Join(plans, ", "), core.BillingSubscription, nil)
	n := 0
	for _, in := range p.Instances {
		if in.UserID == "" {
			continue
		}
		base, err := regionalBase(in.RegionDomain)
		if err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
		reset := idekit.TimeP(in.RefreshAt)
		for _, t := range in.Teams {
			if t.ID == "" {
				continue
			}
			var budget struct {
				Usage       float64  `json:"usage"`
				BudgetLimit *float64 `json:"budget_limit"`
			}
			th := map[string]string{"Authorization": h["Authorization"], "x-instance-id": in.InstanceID, "x-team-id": t.ID}
			u := base + "/admin/v1/teams/" + url.PathEscape(t.ID) + "/users/" + url.PathEscape(in.UserID)
			if err := idekit.JSON(ctx, env, idekit.Request{URL: u, Header: th}, &budget); err != nil {
				return nil, idekit.Errf(id, "%v", err)
			}
			limit := budget.BudgetLimit
			if limit == nil {
				limit = t.BudgetLimit
			}
			name := t.Name
			if name == "" {
				name = t.ID
			}
			window := "monthly"
			if n > 0 {
				window = fmt.Sprintf("monthly_%d", n+1)
			}
			if limit != nil && *limit > 0 {
				b.Amount(window, "Bobcoins · "+name, "credits", max(0, budget.Usage), *limit, reset)
			} else {
				b.Counter(window, "Bobcoins · "+name, "credits", max(0, budget.Usage), reset)
			}
			n++
		}
	}
	if n == 0 {
		return nil, idekit.Errf(id, "no Bob subscription teams visible to this key")
	}
	return b.Result(), nil
}
