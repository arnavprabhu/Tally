package abliteration

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestAbliteration(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/credits": gktest.JSON(`{"data":{"total_credits":20,"total_usage":5}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("abl-key-000001", map[string]string{"base_url": srv.URL}))
	l := gktest.Limit(t, res, "credits")
	if gktest.Ptr(l.UsedPercent) != 25 || gktest.Ptr(l.Used) != 5 || gktest.Ptr(l.Limit) != 20 {
		t.Fatalf("limit %+v", l)
	}
}
