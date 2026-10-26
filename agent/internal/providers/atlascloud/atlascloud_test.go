package atlascloud

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestAtlasCloud(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/public/v1/balance": gktest.JSON(`{"object":"balance","scope":"account","available":{"value":"7.10","currency":"usd"}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("atlas-key-0001", map[string]string{"base_url": srv.URL}))
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 7.10 {
		t.Fatal("balance")
	}
}
