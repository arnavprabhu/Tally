package xkiro

import (
	"encoding/json"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestParse(t *testing.T) {
	var m map[string]any
	_ = json.Unmarshal([]byte(`{"object":"usage","plan":null,"user":{"email":"dev@example.com"},"free_tokens":{"used_today":250000,"limit_per_day":1000000,"remaining":750000}}`), &m)
	res, err := parse(m, kittest.Now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pay as you go" || res.Accounts[0].Label != "dev@example.com" {
		t.Errorf("acct %+v", res.Accounts[0])
	}
	l := res.Limits[0]
	if l.Window != "daily" || *l.UsedPercent != 25 || l.ResetsAt == nil || l.ResetsAt.Day() != 27 || l.ResetsAt.Hour() != 0 {
		t.Errorf("limit %+v", l)
	}
	_ = json.Unmarshal([]byte(`{"object":"nope"}`), &m)
	if _, err := parse(map[string]any{"object": "nope"}, kittest.Now); err == nil {
		t.Error("expected parse failure")
	}
}
