package clawrouter

import (
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestClawRouter(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/usage": gktest.JSON(`{"budget":{"configured":true,"ledger":"policy","limitMicros":20000000,"spentMicros":5000000,
			"remainingMicros":15000000,"windowKey":"policy:2026-10"},
			"usage":{"summary":{"requestCount":12,"successCount":11,"errorCount":1,"inputTokens":1000,"outputTokens":200,
			"totalTokens":1200,"actualCostMicros":5000000},"providers":[{"provider":"openai","requestCount":12,"successCount":11,
			"errorCount":1,"totalTokens":1200,"actualCostMicros":5000000}]}}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("claw-key-1234", map[string]string{"base_url": srv.URL}))
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 25 || !l.ResetsAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("limit %+v", l)
	}
	ev := res.Events[0]
	if ev.CostUSD != 5 || ev.Requests != 12 || ev.Tokens.Input != 1000 || ev.Tokens.Output != 200 || ev.Time.Day() != 1 {
		t.Fatalf("event %+v", ev)
	}
}
