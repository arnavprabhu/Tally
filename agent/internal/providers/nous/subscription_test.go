package nous

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

// Usage-window ("window plan") account as Hermes' nous_account.py / usage_gauges.py parse it.
const windowAccount = `{"user":{"email":"w@example.com"},"organisation":{"id":"org_1","name":"Acme","slug":"acme"},
 "subscription":{"plan":"Pro","tier":2,"monthly_charge":"20.00","current_period_end":"2026-11-15T00:00:00Z"},
 "paid_service_access":{"allowed":true,"has_active_subscription":true,"active_subscription_is_paid":true,
   "purchased_credits_remaining":"3.5","total_usable_credits":3.5,"member_spend_cap_usd":50,"member_spend_usd":12.5},
 "usage_window":{"gauges":[{"id":"day","scope":"all","label":"day","used_bp":4250,"resets_at_ms":1793059200000},
   {"id":"week","scope":"all","label":"This week","used_bp":10000},
   {"id":"top_tier","scope":"top_tier","label":"Large models","used_bp":125},
   {"id":"bad","scope":"all","used_bp":20000}],"keep_going_on_credits":true}}`

func writeAuth(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWindowPlanGaugesAndPrice(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/oauth/account": apitest.JSON(windowAccount)})
	home := t.TempDir()
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	// Login lives only in a profile (no default-home login).
	writeAuth(t, filepath.Join(home, ".hermes", "profiles", "work", "auth.json"),
		`{"version":1,"providers":{"nous":{"access_token":"tok-w","refresh_token":"r","expires_at":"`+exp+`"}}}`)
	env := s.Env("", nil)
	env.Home = home
	if !p().Detect(env) {
		t.Fatal("detect via profile")
	}
	res := apitest.Collect(t, p(), env)
	a := res.Accounts[0]
	if a.PlanName != "Pro" || a.BillingMode != core.BillingSubscription || a.PlanMonthlyUSD == nil || *a.PlanMonthlyUSD != 20 || a.Label != "w@example.com" {
		t.Fatalf("account = %+v", a)
	}
	d := apitest.Limit(res, "daily")
	if d == nil || apitest.Val(d.UsedPercent) != 42.5 || d.ResetsAt == nil || d.Label != "Daily usage" {
		t.Fatalf("daily = %+v", d)
	}
	if w := apitest.Limit(res, "weekly"); w == nil || apitest.Val(w.UsedPercent) != 100 || w.Label != "This week" {
		t.Fatalf("weekly = %+v", w)
	}
	if tt := apitest.Limit(res, "monthly_top_tier"); tt == nil || apitest.Val(tt.UsedPercent) != 1.25 {
		t.Fatalf("top tier = %+v", tt)
	}
	if apitest.Limit(res, "window_bad") != nil {
		t.Fatal("invalid gauge must be dropped")
	}
	if c := apitest.Limit(res, "credits"); c == nil || apitest.Val(c.Limit) != 3.5 {
		t.Fatalf("credits = %+v", c)
	}
	if m := apitest.Limit(res, "member_spend_cap"); m == nil || apitest.Val(m.UsedPercent) != 25 {
		t.Fatalf("spend cap = %+v", m)
	}
	if got := s.Requests[0].Header.Get("Authorization"); got != "Bearer tok-w" {
		t.Fatalf("auth header = %q", got)
	}
}

func TestSharedStoreFresherThanProfile(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/oauth/account": apitest.JSON(account)})
	home := t.TempDir()
	soon := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	later := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"providers":{"nous":{"access_token":"stale","expires_at":"`+soon+`"}}}`)
	writeAuth(t, filepath.Join(home, ".hermes", "shared", "nous_auth.json"), `{"access_token":"fresh","refresh_token":"r","expires_at":"`+later+`"}`)
	env := s.Env("", nil)
	env.Home = home
	apitest.Collect(t, p(), env)
	if got := s.Requests[0].Header.Get("Authorization"); got != "Bearer fresh" {
		t.Fatalf("auth header = %q", got)
	}
}

func TestPoolInferenceKeyIgnoredOAuthUsed(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"credential_pool":{"nous":[{"auth_type":"api_key","access_token":"sk-opaque"}]}}`)
	env := apitest.NewServer(t, nil).Env("", nil)
	env.Home = home
	if p().Detect(env) {
		t.Fatal("an opaque inference key cannot read the account API")
	}
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"credential_pool":{"nous":[{"auth_type":"api_key","access_token":"sk-opaque"},
	  {"auth_type":"oauth","access_token":"tok-pool","expires_at":"`+exp+`","priority":1}]}}`)
	if cs := parseAuthFile(mustRead(t, filepath.Join(home, ".hermes", "auth.json"))); len(cs) != 1 || cs[0].token != "tok-pool" {
		t.Fatalf("pool creds = %+v", cs)
	}
}

// TestExpiredPrimaryFallsBackToPool: an expired providers.nous login must not mask a live
// OAuth token in credential_pool.nous (Hermes refreshes them independently).
func TestExpiredPrimaryFallsBackToPool(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/oauth/account": apitest.JSON(account)})
	home := t.TempDir()
	soon := time.Now().Add(30 * time.Second).UTC().Format(time.RFC3339) // inside expirySkew
	live := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"providers":{"nous":{"access_token":"tok-old","expires_at":"2020-01-01T00:00:00Z"}},
	  "credential_pool":{"nous":[{"auth_type":"oauth","access_token":"tok-soon","expires_at":"`+soon+`","priority":0},
	  {"auth_type":"oauth","access_token":"tok-live","expires_at":"`+live+`","priority":1}]}}`)
	env := s.Env("", nil)
	env.Home = home
	cr, err := resolve(env, time.Now())
	if err != nil || cr.token != "tok-live" {
		t.Fatalf("resolve = %+v, %v", cr, err)
	}
	apitest.Collect(t, p(), env)
	if got := s.Requests[0].Header.Get("Authorization"); got != "Bearer tok-live" {
		t.Fatalf("auth header = %q", got)
	}
	// every candidate expired → still the "login expired" error
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"providers":{"nous":{"access_token":"tok-old","expires_at":"2020-01-01T00:00:00Z"}},
	  "credential_pool":{"nous":[{"auth_type":"oauth","access_token":"tok-soon","expires_at":"`+soon+`"}]}}`)
	if _, err := resolve(env, time.Now()); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("all expired: err = %v", err)
	}
}

func TestGuestIsFree(t *testing.T) {
	isolate(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/oauth/account": apitest.JSON(`{"account_tier":"anonymous","paid_service_access":{"allowed":false,"paid_access":false,"total_usable_credits":0}}`)})
	home := t.TempDir()
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	writeAuth(t, filepath.Join(home, ".hermes", "auth.json"), `{"providers":{"nous":{"auth_method":"anonymous","account_tier":"anonymous",
	  "connectors_token":{"access_token":"tok-guest","expires_at":"`+exp+`"}}}}`)
	env := s.Env("", nil)
	env.Home = home
	res := apitest.Collect(t, p(), env)
	if a := res.Accounts[0]; a.BillingMode != core.BillingFree || a.PlanName != "Free (guest)" {
		t.Fatalf("account = %+v", a)
	}
}

func TestHermesHomeProfileEnv(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	prof := filepath.Join(root, "custom", "profiles", "p1")
	t.Setenv("HERMES_HOME", prof)
	writeAuth(t, filepath.Join(root, "custom", "shared", "nous_auth.json"), `{"access_token":"x","refresh_token":"r"}`)
	env := apitest.NewServer(t, nil).Env("", nil)
	env.Home = t.TempDir()
	if !p().Detect(env) {
		t.Fatal("shared store under a custom HERMES_HOME root should be found")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
