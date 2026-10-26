package parallel

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestParallel(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"POST /api/rpc/billing/payments/refresh-balance": gktest.JSON(`{"kind":"ok","data":{"balance":2550,"pendingDebitBalanceCents":0}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("session=abc", map[string]string{"base_url": srv.URL}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 25.5 {
		t.Fatal("balance")
	}
}

func TestParallelSignedOut(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"POST /api/rpc/billing/payments/refresh-balance": {Body: "<html>login</html>", Header: map[string]string{"Content-Type": "text/html"}},
	})
	_, err := Provider.Collect(t.Context(), gktest.Env("session=abc", map[string]string{"base_url": srv.URL}))
	if err == nil {
		t.Fatal("expected session error")
	}
}
