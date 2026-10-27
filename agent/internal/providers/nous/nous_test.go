package nous

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func isolate(t *testing.T) {
	for _, k := range []string{"HERMES_HOME", "NOUS_PORTAL_BASE_URL", "HERMES_PORTAL_BASE_URL", "NOUS_PORTAL_ACCESS_TOKEN", "HERMES_SHARED_AUTH_DIR", "HERMES_DATA_DIR_SUFFIX"} {
		t.Setenv(k, "")
	}
}

// Account shape from CodexBar Resources/Plugins/nous.js / NousPluginTests.
const account = `{"user":{"email":"me@example.com"},"organisation":{"name":"Acme"},
 "subscription":{"plan":"Plus","monthly_credits":20,"credits_remaining":"15","rollover_credits":2,"current_period_end":"2026-11-01T00:00:00Z"},
 "paid_service_access":{"has_active_subscription":true,"purchased_credits_remaining":5,"total_usable_credits":22}}`

func TestHermesAuthFile(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/oauth/account": apitest.JSON(account)})
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".hermes"), 0o700)
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	os.WriteFile(filepath.Join(home, ".hermes", "auth.json"), []byte(`{"providers":{"nous":{"access_token":"tok-abc","expires_at":"`+exp+`","portal_base_url":"https://evil.example.com"}}}`), 0o600)
	env := s.Env("", nil)
	env.Home = home
	if !p().Detect(env) {
		t.Fatal("detect")
	}
	res := apitest.Collect(t, p(), env)
	m := apitest.Limit(res, "monthly")
	if m == nil || apitest.Val(m.UsedPercent) != 25 || m.ResetsAt == nil {
		t.Fatalf("monthly = %+v", m)
	}
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 5 {
		t.Fatalf("credits = %+v", c)
	}
	a := res.Accounts[0]
	if a.Label != "me@example.com" || a.PlanName != "Plus" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("account = %+v", a)
	}
	// untrusted stored portal must fall back to the default portal host
	if h := s.Requests[0].Host; h != "portal.nousresearch.com" {
		t.Fatalf("host = %s", h)
	}
}

func TestExpiredLogin(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, nil)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".hermes"), 0o700)
	os.WriteFile(filepath.Join(home, ".hermes", "auth.json"), []byte(`{"access_token":"x","expires_at":"2020-01-01T00:00:00Z"}`), 0o600)
	env := s.Env("", nil)
	env.Home = home
	if _, err := p().Collect(t.Context(), env); err == nil {
		t.Fatal("expected expiry error")
	}
}

func TestDetectIgnoresOtherHermesProviders(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".hermes"), 0o700)
	os.WriteFile(filepath.Join(home, ".hermes", "auth.json"), []byte(`{"version":1,"providers":{"anthropic":{"access_token":"x"}},"credential_pool":{}}`), 0o600)
	env := apitest.NewServer(t, nil).Env("", nil)
	env.Home = home
	if p().Detect(env) {
		t.Fatal("Detect should require a nous credential")
	}
}
