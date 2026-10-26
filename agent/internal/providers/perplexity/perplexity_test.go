package perplexity

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shape from CodexBar Resources/Plugins/perplexity.js / CookieReferencePerplexityModels.swift.
func TestCredits(t *testing.T) {
	future := strconv.FormatInt(time.Now().Add(72*time.Hour).Unix(), 10)
	body := `{"balance_cents":1234,"renewal_date_ts":` + future + `,"current_period_purchased_cents":0,"total_usage_cents":700,
	 "credit_grants":[{"type":"recurring","amount_cents":500},{"type":"promotional","amount_cents":1000,"expires_at_ts":` + future + `},
	 {"type":"promotional","amount_cents":999,"expires_at_ts":1000},{"type":"purchased","amount_cents":2000}]}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/rest/billing/credits": func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Cookie"), "__Secure-authjs.session-token=") {
			apitest.Status(401, `{}`)(w, r)
			return
		}
		apitest.JSON(body)(w, r)
	}})
	res := apitest.Collect(t, p(), s.Env("session-token-value", nil))
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.Used) != 5 || apitest.Val(m.Limit) != 5 || m.ResetsAt == nil {
		t.Fatalf("recurring = %+v", m)
	}
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Used) != 2 || apitest.Val(c.Limit) != 20 {
		t.Fatalf("purchased = %+v", c)
	}
	if b := apitest.Limit(res, "bonus_credits"); b == nil || apitest.Val(b.Used) != 0 || apitest.Val(b.Limit) != 10 {
		t.Fatalf("promo = %+v", b)
	}
	a := res.Accounts[0]
	if a.PlanName != "Pro" || a.BillingMode != core.BillingSubscription || a.PlanMonthlyUSD == nil || *a.PlanMonthlyUSD != 20 {
		t.Fatalf("account = %+v", a)
	}
}

func TestChunkedCookieHeader(t *testing.T) {
	got := cookies("Cookie: a=1; __Secure-next-auth.session-token.1=BBB; __Secure-next-auth.session-token.0=AAA")
	if len(got) != 1 || got[0] != "__Secure-next-auth.session-token=AAABBB" {
		t.Fatalf("cookies = %v", got)
	}
}

func TestRejected(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/rest/billing/credits": apitest.Status(403, `{}`)})
	_, err := p().Collect(t.Context(), s.Env("bad-token", nil))
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}
