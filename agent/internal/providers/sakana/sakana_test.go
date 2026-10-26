package sakana

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// HTML shaped after the patterns CodexBar's sakana.js scrapes.
const billingHTML = `<html><body>
<div data-slot="card-title" class="x"><span>Pro</span> <span class="muted">$20/month</span></div>
<div data-slot="card"><p class="label">5-hour</p><p class="v">37.5% used</p><p class="r">Resets on October 27, 2026 at 3:05 PM</p>
<p class="label">Weekly</p><p class="v">12% used</p><p>Resets on November 2, 2026 at 12:00 AM</p></div></body></html>`

const paygHTML = `<section><h2 class="t">Credit balance</h2><div><p class="text-2xl tabular-nums font-bold">$1,234.50</p></div>
<h2>Usage</h2><span>Total: $3.00</span></section>`

func TestBilling(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/billing": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Query().Get("tab") == "payAsYouGo" {
			w.Write([]byte(paygHTML))
			return
		}
		w.Write([]byte(billingHTML))
	}})
	res := apitest.Collect(t, p(), s.Env("session=abc; other=1", nil))
	sess := apitest.Limit(res, "session")
	if sess == nil || apitest.Val(sess.UsedPercent) != 37.5 || sess.ResetsAt == nil || sess.ResetsAt.Hour() != 15 || sess.ResetsAt.Day() != 27 {
		t.Fatalf("session = %+v", sess)
	}
	if w := apitest.Limit(res, "weekly"); w == nil || apitest.Val(w.UsedPercent) != 12 || w.ResetsAt == nil || w.ResetsAt.Hour() != 0 {
		t.Fatalf("weekly = %+v", w)
	}
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 1234.5 {
		t.Fatalf("credits = %+v", c)
	}
	a := res.Accounts[0]
	if a.PlanName != "Pro" || a.PlanMonthlyUSD == nil || *a.PlanMonthlyUSD != 20 {
		t.Fatalf("account = %+v", a)
	}
}

func TestLoginRedirect(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/billing": func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	}})
	_, err := p().Collect(t.Context(), s.Env("session=abc", nil))
	if err == nil || !strings.Contains(err.Error(), "login required") {
		t.Fatalf("err = %v", err)
	}
}
