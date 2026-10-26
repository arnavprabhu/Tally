package windsurf

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
	_ "modernc.org/sqlite"
)

func TestLocalCacheQuota(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, "Library", "Application Support", "Windsurf", "User", "globalStorage", "state.vscdb")
	os.MkdirAll(filepath.Dir(p), 0o755)
	db, _ := sql.Open("sqlite", "file:"+p)
	db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`)
	db.Exec(`INSERT INTO ItemTable VALUES ('windsurf.settings.cachedPlanInfo', ?)`,
		`{"planName":"Pro","endTimestamp":1793500000000,"quotaUsage":{"dailyRemainingPercent":75,"weeklyRemainingPercent":40,"dailyResetAtUnix":1793050000},"usage":{"messages":500,"usedMessages":100}}`)
	db.Close()
	env := idekit.TestEnv(home, nil, "")
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro" || *res.Accounts[0].PlanMonthlyUSD != 15 {
		t.Fatalf("%+v", res.Accounts[0])
	}
	if len(res.Limits) != 2 || *res.Limits[0].UsedPercent != 25 || *res.Limits[1].UsedPercent != 60 || res.Limits[0].ResetsAt == nil {
		t.Fatalf("%+v", res.Limits)
	}
}

func TestLocalCacheCountsFallback(t *testing.T) {
	info, err := parseCachedPlanInfo([]byte(`{"planName":"Free","usage":{"messages":50,"remainingMessages":10,"flowActions":200,"usedFlowActions":50}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := info.result()
	if len(r.Limits) != 2 || *r.Limits[0].Used != 40 || *r.Limits[1].UsedPercent != 25 || r.Accounts[0].BillingMode != "free" {
		t.Fatalf("%+v", r.Limits)
	}
}

func TestWebPlanStatus(t *testing.T) {
	// Build a GetPlanStatusResponse: {1: {1: {2:"Teams"}, 14: 80, 15: 55, 17: 1793050000, 18: 1793400000}}
	info := idekit.ProtoAppendBytes(nil, 2, []byte("Teams"))
	ps := idekit.ProtoAppendBytes(nil, 1, info)
	ps = idekit.ProtoAppendVarint(ps, 14, 80)
	ps = idekit.ProtoAppendVarint(ps, 15, 55)
	ps = idekit.ProtoAppendVarint(ps, 17, 1793050000)
	ps = idekit.ProtoAppendVarint(ps, 18, 1793400000)
	resp := idekit.ProtoAppendBytes(nil, 1, ps)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fs, _ := idekit.ProtoDecode(body)
		if r.Header.Get("x-devin-auth1-token") != "a1" || len(fs) != 2 || string(fs[0].Bytes) != "st" {
			w.WriteHeader(401)
			return
		}
		w.Write(resp)
	}))
	defer srv.Close()
	planStatusURL = srv.URL
	key := `{"devin_session_token":"st","devin_auth1_token":"a1","devin_account_id":"acc","devin_primary_org_id":"org"}`
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), key))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Teams" || *res.Limits[0].UsedPercent != 20 || *res.Limits[1].UsedPercent != 45 || res.Limits[1].ResetsAt.Unix() != 1793400000 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if _, err := parseBundle(`{"devin_session_token":"x"}`); err == nil {
		t.Fatal("incomplete bundle accepted")
	}
}
