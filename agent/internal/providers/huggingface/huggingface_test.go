package huggingface

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit/gktest"
)

func TestHuggingFace(t *testing.T) {
	srv := gktest.Serve(t, map[string]gktest.Route{
		"/api/whoami-v2": gktest.JSON(`{"type":"user","id":"u123","name":"alice","email":"alice@x.com","isPro":true}`),
		"/api/settings/billing/usage-v2": gktest.JSON(`{"usage":{"inferenceProviders":{"usedNanoUsd":3500000000,"includedNanoUsd":2000000000,
			"limitNanoUsd":10000000000,"numRequests":42}}}`),
		"/api/spaces/zero-gpu/quota": gktest.JSON(`{"base":1500,"current":1200,"resetsAt":"2026-10-27T00:00:00Z"}`),
	})
	res := gktest.Collect(t, Provider, gktest.Env("hf_token_123456", map[string]string{"base_url": srv.URL}))
	a := res.Accounts[0]
	if a.Label != "alice@x.com" || a.PlanName != "PRO" || a.AccountKey != core.AccountKey("huggingface:u123") {
		t.Fatalf("account %+v", a)
	}
	ev := res.Events[0]
	if !gktest.Near(ev.CostUSD, 1.5) || ev.Requests != 42 {
		t.Fatalf("event %+v", ev)
	}
	if !gktest.Near(gktest.Ptr(gktest.Limit(t, res, "monthly").UsedPercent), 15) {
		t.Fatal("monthly pct")
	}
	if !gktest.Near(gktest.Ptr(gktest.Limit(t, res, "zerogpu").UsedPercent), 20) {
		t.Fatal("zerogpu pct")
	}
}

func TestHuggingFaceTokenFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HF_TOKEN_PATH", "")
	t.Setenv("HF_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	p := filepath.Join(home, ".cache", "huggingface", "token")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("hf_file_token\n"), 0o600)
	env := (&core.Env{Home: home}).WithAPIKey("")
	if !Provider.Detect(env) || token(env) != "hf_file_token" {
		t.Fatal("token file not detected")
	}
}
