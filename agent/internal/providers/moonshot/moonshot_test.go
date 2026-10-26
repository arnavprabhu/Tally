package moonshot

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shape from CodexBar Resources/Plugins/moonshot.js / MoonshotCurrencyNativeProofTests.
const ok = `{"code":0,"data":{"available_balance":49.58894,"voucher_balance":46.58893,"cash_balance":3.00001},"scode":"0x0","status":true}`

func TestInternational(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/users/me/balance": apitest.JSON(ok)})
	res := apitest.Collect(t, p(), s.Env("sk-moonshot-abcd1234", nil))
	l := apitest.Limit(res, "credits")
	if l == nil || !apitest.Near(apitest.Val(l.Limit), 49.58894) || l.Unit != "usd" {
		t.Fatalf("limit = %+v", l)
	}
	if h := s.Requests[0].Host; h != "api.moonshot.ai" {
		t.Fatalf("host = %s", h)
	}
}

func TestChinaCNY(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/users/me/balance": apitest.JSON(
		`{"code":0,"data":{"available_balance":100,"voucher_balance":0,"cash_balance":-5},"scode":"0x0","status":true}`)})
	res := apitest.Collect(t, p(), s.Env("sk-moonshot-abcd1234", map[string]string{"region": "china"}))
	l := apitest.Limit(res, "credits")
	if l == nil || !apitest.Near(apitest.Val(l.Limit), 14) || !strings.Contains(l.Label, "deficit") {
		t.Fatalf("limit = %+v", l)
	}
	if h := s.Requests[0].Host; h != "api.moonshot.cn" {
		t.Fatalf("host = %s", h)
	}
}

func TestAPIError(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/users/me/balance": apitest.JSON(
		`{"code":5,"data":{"available_balance":0,"voucher_balance":0,"cash_balance":0},"scode":"0x5","status":false}`)})
	if _, err := p().Collect(t.Context(), s.Env("k-123456789", nil)); err == nil {
		t.Fatal("expected error")
	}
}
