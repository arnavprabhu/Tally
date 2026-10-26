package opencodego

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestCollect(t *testing.T) {
	dir := t.TempDir()
	env := kittest.Env(t, dir)
	env.Options["db_path"] = kittest.OpenCodeFixture(t, dir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer go-key-123" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"usage":{"rolling":{"usagePercent":12.5,"resetInSec":3600},"weekly":{"usagePercent":0.5,"resetAt":"2026-10-30T00:00:00Z"},"monthly":{"usagePercent":40}}}`))
	}))
	defer srv.Close()
	old := usageURL
	usageURL = srv.URL
	defer func() { usageURL = old }()

	p := provider{}
	if !p.Detect(env) {
		t.Fatal("not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 || res.Events[0].Model != "glm-5" || res.Events[0].CostUSD != 0.01 {
		t.Fatalf("events %+v", res.Events)
	}
	want := map[string]float64{"session": 12.5, "weekly": 0.5, "monthly": 40}
	if len(res.Limits) != 3 {
		t.Fatalf("limits %+v", res.Limits)
	}
	for _, l := range res.Limits {
		if *l.UsedPercent != want[l.Window] {
			t.Errorf("%s = %v", l.Window, *l.UsedPercent)
		}
	}
	if len(res.Accounts) != 1 || res.Accounts[0].PlanName != "OpenCode Go" {
		t.Errorf("accounts %+v", res.Accounts)
	}
}

func TestLegacyAuthJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	kittest.Write(t, filepath.Join(home, ".local", "share", "opencode", "auth.json"), `{"opencode-go":{"type":"api","key":"legacy-key"},"openai":{"type":"oauth","access":"x"}}`)
	env := kittest.Env(t, home)
	if tok, explicit := resolveToken(context.Background(), env); tok != "legacy-key" || explicit {
		t.Errorf("token %q %v", tok, explicit)
	}
	if !(provider{}).Detect(env) {
		t.Error("legacy key should detect")
	}
}
