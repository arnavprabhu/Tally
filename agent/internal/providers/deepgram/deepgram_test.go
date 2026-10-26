package deepgram

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestDeepgram(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/projects": gktest.JSON(`{"projects":[{"project_id":"p1","name":"Main"}]}`),
		"/projects/p1/usage/breakdown": gktest.JSON(`{"start":"2026-10-01","end":"2026-10-26","resolution":{"units":"day","amount":1},
			"results":[{"hours":1.5,"total_hours":2,"requests":10,"tokens_in":100,"tokens_out":50},{"requests":5,"tokens_in":1,"tts_characters":20}]}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("dg-key-123456", map[string]string{"base_url": srv.URL}))
	if srv.Find("/projects").Header.Get("Authorization") != "Token dg-key-123456" {
		t.Fatal("auth")
	}
	if q := srv.Find("/projects/p1/usage/breakdown").URL.Query(); q.Get("start") != "2026-10-01" || q.Get("end") != "2026-10-26" {
		t.Fatalf("query %v", q)
	}
	if res.Accounts[0].Label != "Project Main" {
		t.Fatal("label")
	}
	ev := res.Events[0]
	if ev.Requests != 15 || ev.Tokens.Input != 101 || ev.Tokens.Output != 50 {
		t.Fatalf("event %+v", ev)
	}
}
