package kiro

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const usageFixture = `{"nextDateReset":1793577600,"subscriptionInfo":{"subscriptionTitle":"KIRO PRO"},"userInfo":{"email":"me@example.com"},
 "overageConfiguration":{"overageStatus":"ENABLED"},
 "usageBreakdownList":[{"resourceType":"CREDIT","currentUsageWithPrecision":1100.5,"usageLimitWithPrecision":1000,"currentOveragesWithPrecision":100.5,"overageCapWithPrecision":500,"currency":"USD"},
  {"resourceType":"OTHER","currentUsageWithPrecision":1,"usageLimitWithPrecision":2}]}`

func TestParse(t *testing.T) {
	var m map[string]any
	_ = json.Unmarshal([]byte(usageFixture), &m)
	res, err := parse(m)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "KIRO PRO" || res.Accounts[0].Label != "me@example.com" {
		t.Errorf("acct %+v", res.Accounts[0])
	}
	if len(res.Limits) != 2 {
		t.Fatalf("limits %+v", res.Limits)
	}
	mo := res.Limits[0]
	if mo.Window != "monthly" || *mo.Used != 1000 || *mo.Limit != 1000 || *mo.UsedPercent != 100 || mo.ResetsAt == nil {
		t.Errorf("monthly %+v", mo)
	}
	if ov := res.Limits[1]; ov.Window != "overage" || *ov.Used != 100.5 || *ov.Limit != 500 {
		t.Errorf("overage %+v", ov)
	}
}

func TestEndpointFor(t *testing.T) {
	if ep, ok := endpointFor("arn:aws:codewhisperer:us-east-1:123456789012:profile/ABC"); !ok || ep != profileEndpoints["us-east-1"] {
		t.Error("us-east-1")
	}
	if _, ok := endpointFor("arn:aws:codewhisperer:ap-south-1:1:profile/x"); ok {
		t.Error("unsupported region accepted")
	}
	if _, ok := endpointFor("arn:aws:s3:us-east-1:1:profile/x"); ok {
		t.Error("bad service accepted")
	}
}

func TestCollectFromCLIState(t *testing.T) {
	home := t.TempDir()
	db := filepath.Join(home, "data.sqlite3")
	kittest.SQL(t, db,
		`CREATE TABLE auth_kv (key TEXT PRIMARY KEY, value TEXT)`,
		`CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT)`,
		`INSERT INTO auth_kv VALUES ('kirocli:odic:token','{"access_token":"aoa-token","expires_at":"2026-10-26T16:00:00Z","refresh_token":"r"}')`,
		`INSERT INTO state VALUES ('api.codewhisperer.profile','{"arn":"arn:aws:codewhisperer:us-east-1:123:profile/P1"}')`,
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer aoa-token" || r.Header.Get("X-Amz-Target") != "AmazonCodeWhispererService.GetUsageLimits" {
			w.WriteHeader(403)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["profileArn"] != "arn:aws:codewhisperer:us-east-1:123:profile/P1" {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write([]byte(usageFixture))
	}))
	defer srv.Close()
	old := profileEndpoints["us-east-1"]
	profileEndpoints["us-east-1"] = srv.URL
	defer func() { profileEndpoints["us-east-1"] = old }()

	env := kittest.Env(t, home)
	env.Options["db_path"] = db
	if !(provider{}).Detect(env) {
		t.Fatal("not detected")
	}
	res, err := provider{}.Collect(context.Background(), env)
	if err != nil || len(res.Limits) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	// Expired token → skipped without network.
	env.Now = kittest.Now.Add(3 * 3600e9)
	res, err = provider{}.Collect(context.Background(), env)
	if err != nil || len(res.Limits) != 0 {
		t.Errorf("expired: %v %+v", err, res)
	}
}
