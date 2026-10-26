package idekit

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// Test helpers shared by provider unit tests (synthetic data only).

// FakeJWT builds an unsigned JWT with the given claims.
func FakeJWT(claims map[string]any) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	b, _ := json.Marshal(claims)
	return h + "." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

// TestEnv returns an Env for tests: home dir, fixed clock, given HTTP client and key.
func TestEnv(home string, hc *http.Client, key string) *core.Env {
	if hc == nil {
		hc = http.DefaultClient
	}
	e := &core.Env{
		Home:    home,
		OS:      "darwin",
		HTTP:    hc,
		Now:     time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC),
		Since:   time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Options: map[string]string{},
		Logf:    func(string, ...any) {},
	}
	return e.WithAPIKey(key)
}
