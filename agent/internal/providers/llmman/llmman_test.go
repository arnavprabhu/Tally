package llmman

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestLLMMan(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/llmman/node": gktest.JSON(`{"memory":32000000000,"loaded":{"qwen":8000000000},"stored":{"qwen":8000000000,"llama":4000000000}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("", map[string]string{"base_url": srv.URL}))
	if srv.Find("/llmman/node").Header.Get("Authorization") != "" {
		t.Fatal("unexpected auth")
	}
	if res.Accounts[0].BillingMode != core.BillingFree {
		t.Fatal("billing")
	}
	if gktest.Ptr(gktest.Limit(t, res, "memory").UsedPercent) != 25 {
		t.Fatal("memory")
	}
}
