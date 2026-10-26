package groq

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func fakeJWT(claims string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(claims)) + ".sig"
}

func clearEnv(t *testing.T) {
	for _, k := range []string{"GROQ_SESSION_JWT", "GROQ_API_URL", "GROQ_STYTCH_URL", "GROQ_STYTCH_PUBLIC_TOKEN"} {
		t.Setenv(k, "")
	}
}

// Activity row shape from CodexBar GroqConsoleFetcher.swift / GroqConsoleFetcherTests.swift.
func TestStytchRefreshAndActivity(t *testing.T) {
	clearEnv(t)
	jwt := fakeJWT(`{"https://groq.com/organization":{"id":"org_123"}}`)
	day := time.Now().UTC().Truncate(24 * time.Hour).Unix()
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"POST /sdk/v1/b2b/sessions/authenticate": apitest.JSON(`{"data":{"session_jwt":"` + jwt + `"}}`),
		"/platform/v1/organizations/org_123/activity": apitest.Value(map[string]any{"data": []any{
			map[string]any{"organization_name": "Acme", "model": "llama-3.3-70b-versatile", "timestamp": day, "num_requests": 4,
				"n_context_tokens_total": 1000, "n_non_cached_context_tokens_total": 800, "n_generated_tokens_total": 300, "cost": 0.0123},
		}}),
	})
	res := apitest.Collect(t, p(), s.Env("opaque-stytch-session-token", nil))
	if len(res.Events) != 1 {
		t.Fatalf("events = %+v", res.Events)
	}
	e := res.Events[0]
	if e.Model != "llama-3.3-70b-versatile" || e.Tokens.Input != 800 || e.Tokens.CacheRead != 200 || e.Tokens.Output != 300 ||
		e.Requests != 4 || !apitest.Near(e.CostUSD, 0.0123) || e.Source != core.SourceBillingAPI {
		t.Fatalf("event = %+v", e)
	}
	if res.Accounts[0].Label != "Acme" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	auth := s.Seen("/sdk/v1/b2b/sessions/authenticate")[0]
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(defaultStytchToken+":opaque-stytch-session-token"))
	if auth.Header.Get("Authorization") != want || auth.Host != "api.stytchb2b.groq.com" || !strings.Contains(auth.Body, `"session_duration_minutes":30`) {
		t.Fatalf("stytch request = %+v", auth)
	}
	act := s.Seen("/platform/v1/organizations/org_123/activity")[0]
	if act.Header.Get("Authorization") != "Bearer "+jwt || !strings.Contains(act.Query, "start_date=") {
		t.Fatalf("activity request = %+v", act)
	}
}

func TestAPIKeyRejected(t *testing.T) {
	clearEnv(t)
	s := apitest.NewServer(t, nil)
	_, err := p().Collect(t.Context(), s.Env("gsk_abcdefghijklmnop", nil))
	if err == nil || !strings.Contains(err.Error(), "stytch_session") {
		t.Fatalf("err = %v", err)
	}
}

func TestExpiredSession(t *testing.T) {
	clearEnv(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"POST /sdk/v1/b2b/sessions/authenticate": apitest.Status(401, `{}`)})
	_, err := p().Collect(t.Context(), s.Env("old-session", nil))
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}
