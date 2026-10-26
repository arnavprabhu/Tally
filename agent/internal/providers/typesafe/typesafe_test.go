package typesafe

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestTypeSafe(t *testing.T) {
	action := "0123456789abcdef0123456789abcdef01234567"
	srv := gktest.Serve(t, map[string]gktest.Route{
		"GET /settings/billing": {Body: `<html><script src="/_next/static/chunks/app.js"></script></html>`, Header: map[string]string{"Content-Type": "text/html"}},
		"/_next/static/chunks/app.js": {Body: `createServerReference("` + action + `",callServer,void 0,findSourceMapURL,"getBillingOverviewResult")`,
			Header: map[string]string{"Content-Type": "application/javascript"}},
		"POST /settings/billing": {Body: "0:[\"$@1\",[\"x\"]]\n1:{\"ok\":true,\"data\":{\"billing\":{\"spent\":12.5,\"balance\":7.25,\"cycleLabel\":\"Oct 2026\",\"plan\":\"pro_monthly\",\"credits\":[]}}}\n",
			Header: map[string]string{"Content-Type": "text/x-component"}},
	})
	res := gktest.Collect(t, Provider, gktest.Env("session=abc", map[string]string{"base_url": srv.URL}))
	var post = srv.Requests[len(srv.Requests)-1]
	if post.Method != "POST" || post.Header.Get("Next-Action") != action {
		t.Fatalf("post %v %v", post.Method, post.Header)
	}
	if res.Accounts[0].PlanName != "Pro Monthly" {
		t.Fatalf("plan %q", res.Accounts[0].PlanName)
	}
	if gktest.Ptr(gktest.Limit(t, res, "credits").Limit) != 7.25 || gktest.Ptr(gktest.Limit(t, res, "cycle_spend").Used) != 12.5 {
		t.Fatal("billing")
	}
}
