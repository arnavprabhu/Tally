package elevenlabs

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestElevenLabs(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/v1/user/subscription": gktest.JSON(`{"tier":"creator","status":"active","character_count":25000,"character_limit":100000,
			"next_character_count_reset_unix":1793491200,"voice_slots_used":3,"voice_limit":30,
			"professional_voice_slots_used":0,"professional_voice_limit":1}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("xi-key-123456", map[string]string{"base_url": srv.URL}))
	if srv.Find("/v1/user/subscription").Header.Get("xi-api-key") != "xi-key-123456" {
		t.Fatal("auth header")
	}
	a := res.Accounts[0]
	if a.PlanName != "Creator" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account %+v", a)
	}
	l := gktest.Limit(t, res, "monthly")
	if gktest.Ptr(l.UsedPercent) != 25 || l.ResetsAt == nil || l.ResetsAt.Unix() != 1793491200 {
		t.Fatalf("monthly %+v", l)
	}
	if gktest.Ptr(gktest.Limit(t, res, "voice_slots").UsedPercent) != 10 {
		t.Fatal("voice slots")
	}
}
