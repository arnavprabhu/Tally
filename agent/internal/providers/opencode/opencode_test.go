package opencode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestCollectLocal(t *testing.T) {
	dir := t.TempDir()
	env := kittest.Env(t, dir)
	env.Options["db_path"] = kittest.OpenCodeFixture(t, dir)
	p := provider{}
	if !p.Detect(env) {
		t.Fatal("not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 3 {
		t.Fatalf("events = %d", len(res.Events))
	}
	var recorded float64
	for _, e := range res.Events {
		if e.Model == "glm-5" {
			t.Error("opencode-go row leaked into opencode")
		}
		if e.Provider != id || e.AccountKey != "" {
			t.Errorf("bad event %+v", e)
		}
		recorded += e.CostUSD
	}
	if recorded < 0.752 {
		t.Errorf("recorded cost not used: %v", recorded)
	}
}

func TestCollectT3Instance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("OPENCODE_DB", "")
	env := kittest.Env(t, home)
	kittest.Write(t, filepath.Join(home, ".t3", "userdata", "settings.json"), `{
	  "providerInstances": {
	    "opencode_go_2": {"driver": "opencode", "environment": [
	      {"name": "XDG_DATA_HOME", "value": "~/.local/share/opencode-go2"}
	    ]}
	  }
	}`)
	kittest.OpenCodeFixture(t, filepath.Join(home, ".local", "share", "opencode-go2", "opencode"))

	p := provider{}
	if !p.Detect(env) {
		t.Fatal("T3 Code instance data home not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 3 {
		t.Fatalf("events = %d, want 3", len(res.Events))
	}
	for _, e := range res.Events {
		if e.Model == "glm-5" {
			t.Error("opencode-go row leaked into opencode")
		}
	}

	// t3=off returns to the default data home only.
	env.Options["t3"] = "off"
	if p.Detect(env) {
		t.Error("detected with t3=off and no default DB")
	}
	res, err = p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 0 {
		t.Fatalf("events with t3=off = %d", len(res.Events))
	}
}

func TestConsole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "__Host-console_session=abc" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/console/api/orgs":
			_, _ = w.Write([]byte(`[{"id":"bad id"},{"id":"wrk_123"}]`))
		case "/console/api/go/status":
			if r.Header.Get("x-org-id") != "wrk_123" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"access":{"endsAt":"2026-11-20T00:00:00Z","meters":{"fiveHour":{"usedMicroCents":50,"limitMicroCents":200,"resetsAt":"2026-10-26T18:00:00Z"},"week":{"usedMicroCents":10,"limitMicroCents":100},"month":{"usedMicroCents":1,"limitMicroCents":100,"resetsAt":null}}}}`))
		case "/console/api/billing/status":
			_, _ = w.Write([]byte(`{"billingMode":"prepaid","mode":"pay-as-you-go","balanceMicroCents":"250000000"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	env := kittest.Env(t, t.TempDir())
	acct, limits, err := fetchConsole(context.Background(), env, srv.URL, "Cookie: __Host-console_session=abc")
	if err != nil {
		t.Fatal(err)
	}
	if acct.PlanName != "OpenCode Go" || acct.AccountKey == "" {
		t.Errorf("acct %+v", acct)
	}
	got := map[string]float64{}
	for _, l := range limits {
		if l.UsedPercent != nil {
			got[l.Window] = *l.UsedPercent
		} else if l.Limit != nil {
			got[l.Window] = *l.Limit
		}
	}
	if got["session"] != 25 || got["weekly"] != 10 || got["monthly"] != 1 || got["credits"] != 2.5 {
		t.Errorf("limits %v", got)
	}
	for _, l := range limits {
		if l.Window == "monthly" && l.ResetsAt == nil {
			t.Error("monthly reset should fall back to endsAt")
		}
	}
	if _, _, err := fetchConsole(context.Background(), env, srv.URL, "auth=wrong"); err == nil {
		t.Error("expected auth error")
	}
}
