package kilo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const batchFixture = `[
 {"result":{"data":{"json":{"creditBlocks":[{"amount_mUsd":10000000,"balance_mUsd":2500000},{"amount_mUsd":5000000,"balance_mUsd":5000000}],"totalBalance_mUsd":7500000}}}},
 {"result":{"data":{"json":{"subscription":{"tier":"tier_49","currentPeriodUsageUsd":12,"currentPeriodBaseCreditsUsd":49,"currentPeriodBonusCreditsUsd":1,"nextBillingAt":"2026-11-15T00:00:00Z"}}}}},
 {"error":{"json":{"message":"not found","data":{"code":"NOT_FOUND"}}}}
]`

func TestParseBatch(t *testing.T) {
	var root any
	if err := json.Unmarshal([]byte(batchFixture), &root); err != nil {
		t.Fatal(err)
	}
	acct, limits, err := parseBatch(root, kittest.Now)
	if err != nil {
		t.Fatal(err)
	}
	if acct.PlanName != "Pro" || acct.PlanMonthlyUSD == nil || *acct.PlanMonthlyUSD != 49 {
		t.Errorf("acct %+v", acct)
	}
	if len(limits) != 2 {
		t.Fatalf("limits %+v", limits)
	}
	c := limits[0]
	if c.Window != "credits" || *c.Used != 7.5 || *c.Limit != 15 || *c.UsedPercent != 50 {
		t.Errorf("credits %+v", c)
	}
	p := limits[1]
	if p.Window != "monthly" || *p.Used != 12 || *p.Limit != 50 || p.ResetsAt == nil {
		t.Errorf("pass %+v", p)
	}
}

func TestCollectWithCLIToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	kittest.Write(t, filepath.Join(home, ".local", "share", "kilo", "auth.json"), `{"kilo":{"type":"oauth","access":"cli-token"}}`)
	env := kittest.Env(t, home)
	env.Options["db_path"] = kittest.OpenCodeFixture(t, home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cli-token" || r.URL.Query().Get("batch") != "1" ||
			!strings.Contains(r.URL.Path, "user.getCreditBlocks,kiloPass.getState") {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(batchFixture))
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL + "/api/trpc"
	defer func() { apiBase = old }()

	res, err := provider{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 4 || len(res.Limits) != 2 || len(res.Accounts) != 1 {
		t.Fatalf("events=%d limits=%d accounts=%d", len(res.Events), len(res.Limits), len(res.Accounts))
	}
}

func TestUnauthorizedTRPC(t *testing.T) {
	var root any
	_ = json.Unmarshal([]byte(`[{"error":{"json":{"message":"UNAUTHORIZED","data":{"code":"UNAUTHORIZED"}}}}]`), &root)
	if _, _, err := parseBatch(root, kittest.Now); err == nil {
		t.Error("expected unauthorized")
	}
}
