// Package helmcode reports Helmcode Cloud / NaN Builders per-model token quotas and the
// Cloud prepaid balance from the dashboard API, with a dashboard session Cookie header
// (`tally keys set helmcode`; option tenant=helmcode|nanBuilders, default helmcode).
// Port of CodexBar Resources/Plugins/helmcode.js.
package helmcode

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "helmcode"

type tenant struct{ domain, name string }

var (
	tenants = map[string]tenant{
		"helmcode":    {"helmcode.com", "Helmcode Cloud"},
		"nanbuilders": {"nan.builders", "NaN Builders"},
	}
	// apiOverride replaces https://cloud-api.<domain> in tests.
	apiOverride = ""
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Helmcode",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "Helmcode / NaN Builders model token quotas and prepaid balance",
			Docs:        "Copy the Cookie header from cloud.helmcode.com/dashboard (or cloud.nan.builders): `tally keys set helmcode`; option tenant=nanBuilders for NaN",
		},
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.CookieHeader(idekit.Key(env), "")
	if cookie == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	t, ok := tenants[strings.ToLower(idekit.Opt(env, "tenant"))]
	if !ok {
		t = tenants["helmcode"]
	}
	api := "https://cloud-api." + t.domain
	if apiOverride != "" {
		api = apiOverride
	}
	h := map[string]string{"Cookie": cookie, "Origin": "https://cloud." + t.domain, "Referer": "https://cloud." + t.domain + "/dashboard"}
	var quota map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: api + "/api/usage/quota", Header: h, NoRedirect: true}, &quota); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	var billing, credits map[string]any
	_ = idekit.JSON(ctx, env, idekit.Request{URL: api + "/api/billing", Header: h, NoRedirect: true}, &billing)
	if t.domain == "helmcode.com" {
		_ = idekit.JSON(ctx, env, idekit.Request{URL: api + "/api/billing/credits", Header: h, NoRedirect: true}, &credits)
	}
	return parse(t, quota, billing, credits)
}

type model struct {
	name      string
	cap, used float64
	hours     float64
	resetsAt  *time.Time
}

func parse(t tenant, quota, billing, credits map[string]any) (*core.Result, error) {
	ps := idekit.Str(quota["periodStart"])
	models := idekit.Arr(quota["models"])
	if ps == "" || models == nil {
		return nil, idekit.Errf(id, "quota response format changed")
	}
	premium := idekit.Bool(idekit.Get(billing, "subscription", "premium"))
	var fallback *time.Time
	if st := idekit.ParseTime(ps); !st.IsZero() {
		f := time.Date(st.Year(), st.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		fallback = &f
	}
	var rows []model
	for _, v := range models {
		m := idekit.Obj(v)
		name := idekit.Str(m["model"])
		cap, ok1 := idekit.Num(m["cap"])
		used, ok2 := idekit.Num(m["tokensUsed"])
		if name == "" || !ok1 || !ok2 {
			return nil, idekit.Errf(id, "quota model row format changed")
		}
		hours, hasHours := idekit.Num(m["windowHours"])
		if cap <= 0 || (hasHours && !premium) {
			continue
		}
		r := model{name: name, cap: cap, used: used, hours: hours, resetsAt: fallback}
		if pe := idekit.TimeP(m["periodEnd"]); pe != nil {
			r.resetsAt = pe
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].used/rows[i].cap, rows[j].used/rows[j].cap
		if a != b {
			return a > b
		}
		return rows[i].name < rows[j].name
	})
	b := idekit.NewBuilder(id).Account("", t.name, "", core.BillingSubscription, nil)
	for i, r := range rows {
		window := "monthly"
		if r.hours > 0 {
			window = fmt.Sprintf("rolling_%gh", r.hours)
		}
		if i > 0 || r.hours > 0 {
			window += ":" + r.name
		}
		b.Amount(window, r.name+" tokens", "tokens", r.used, r.cap, r.resetsAt)
	}
	if bal, ok := idekit.Num(credits["balanceMicros"]); ok {
		b.Balance("credits", "Prepaid balance ("+strings.ToUpper(firstNonEmpty(idekit.Str(credits["currency"]), "EUR"))+")", "credits", bal/1e6, nil)
	}
	return b.Result(), nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
