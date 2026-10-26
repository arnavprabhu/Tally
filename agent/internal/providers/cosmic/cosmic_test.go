package cosmic

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestCosmic(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v3/projects/usage": gktest.JSON(`{"usage":{"ai":{"input_tokens":250000,"output_tokens":10}},"plan_info":{"ai_tokens":{"max_input":"1M","max_output":"unlimited"}}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("cos-token-1234", map[string]string{"base_url": srv.URL, "project_id": "proj1"}))
	if srv.Find("/v3/projects/usage").URL.Query().Get("project_id") != "proj1" {
		t.Fatal("project param")
	}
	if gktest.Ptr(gktest.Limit(t, res, "input_tokens").UsedPercent) != 25 {
		t.Fatal("input pct")
	}
	if l := gktest.Limit(t, res, "output_tokens"); l.Limit != nil || gktest.Ptr(l.Used) != 10 {
		t.Fatalf("output %+v", l)
	}
}
