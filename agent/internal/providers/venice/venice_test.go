package venice

import (
	"net/http"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func TestDiemEpoch(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/v1/billing/balance": apitest.JSON(
		`{"canConsume":true,"consumptionCurrency":"DIEM","balances":{"diem":"7.5","usd":0},"diemEpochAllocation":10}`)})
	res := apitest.Collect(t, p(), s.Env("venice-key-12345678", nil))
	d := apitest.Limit(res, "diem_epoch")
	if d == nil || apitest.Val(d.UsedPercent) != 25 {
		t.Fatalf("diem = %+v", d)
	}
	if u := apitest.Limit(res, "credits"); u == nil || apitest.Val(u.Limit) != 0 {
		t.Fatalf("usd = %+v", u)
	}
}

func TestUSD(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/v1/billing/balance": apitest.JSON(
		`{"canConsume":true,"consumptionCurrency":"USD","balances":{"usd":12.34}}`)})
	res := apitest.Collect(t, p(), s.Env("venice-key-12345678", nil))
	if u := apitest.Limit(res, "credits"); u == nil || apitest.Val(u.Limit) != 12.34 {
		t.Fatalf("usd = %+v", u)
	}
}

func TestBadShape(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/v1/billing/balance": apitest.JSON(`{"balances":{}}`)})
	if _, err := p().Collect(t.Context(), s.Env("venice-key-12345678", nil)); err == nil {
		t.Fatal("expected error")
	}
}
