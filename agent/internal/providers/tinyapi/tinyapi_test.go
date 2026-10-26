package tinyapi

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestTinyApi(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/user/credits": gktest.JSON(`{"success":true,"data":{"totalAvailable":321.5}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("sid=abc", map[string]string{"base_url": srv.URL}))
	if l := gktest.Limit(t, res, "credits"); gktest.Ptr(l.Limit) != 321.5 || l.Unit != "credits" {
		t.Fatalf("limit %+v", l)
	}
}
