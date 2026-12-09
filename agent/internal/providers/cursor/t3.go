package cursor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

// T3 Code signs each of its Grok Build (Cursor) provider instances in with a Cursor
// API key of its own, which is the only Cursor credential on a machine that runs Grok
// Build through T3 Code. T3 keeps it as JSON in its server secret store,
// ~/.t3/userdata/secrets/provider-auth-<sha256("6:cursor" + instanceID)>.bin (mode 0600):
//
//	{"version":1,"backendUrl":"https://api2.cursor.sh","apiKey":"crsr_…","createdAtMs":…,"apiKeyExpiresAtMs":…,"email":"…"}
//
// Every instance whose driver is "cursor" in ~/.t3/userdata/settings.json is read
// (plus the default "cursor" instance), so each signed-in account is reported. Set the
// provider option t3=off to stop reading T3 Code's credentials.

const t3CredentialKind = "cursor"

type t3Credential struct {
	instance string
	apiKey   string
	email    string
}

func t3UserData(env *core.Env) string {
	return filepath.Join(idekit.Home(env), ".t3", "userdata")
}

// t3CredentialPath is T3's ProviderCredentialStore key for (kind, instance).
func t3CredentialPath(userdata, instance string) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(len(t3CredentialKind)) + ":" + t3CredentialKind + instance))
	return filepath.Join(userdata, "secrets", "provider-auth-"+hex.EncodeToString(sum[:])+".bin")
}

// t3Instances lists T3 Code's Grok Build instance ids: the default "cursor" one and
// every configured instance with driver "cursor".
func t3Instances(userdata string) []string {
	ids := map[string]bool{t3CredentialKind: true}
	if data, err := os.ReadFile(filepath.Join(userdata, "settings.json")); err == nil {
		var s struct {
			ProviderInstances map[string]struct {
				Driver string `json:"driver"`
			} `json:"providerInstances"`
		}
		if json.Unmarshal(data, &s) == nil {
			for id, inst := range s.ProviderInstances {
				if inst.Driver == t3CredentialKind {
					ids[id] = true
				}
			}
		}
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// t3Credentials reads the unexpired Cursor API keys T3 Code holds, one per instance.
func t3Credentials(env *core.Env) []t3Credential {
	if strings.EqualFold(idekit.Opt(env, "t3"), "off") {
		return nil
	}
	userdata := t3UserData(env)
	now := idekit.Now(env)
	var out []t3Credential
	for _, inst := range t3Instances(userdata) {
		data, err := os.ReadFile(t3CredentialPath(userdata, inst))
		if err != nil {
			continue
		}
		var c struct {
			Version           int     `json:"version"`
			BackendURL        string  `json:"backendUrl"`
			APIKey            string  `json:"apiKey"`
			APIKeyExpiresAtMs float64 `json:"apiKeyExpiresAtMs"`
			Email             string  `json:"email"`
		}
		if json.Unmarshal(data, &c) != nil || c.Version != 1 || strings.TrimSpace(c.APIKey) == "" {
			continue
		}
		// The key is only ever sent to Cursor's own API.
		if u, err := url.Parse(c.BackendURL); c.BackendURL != "" && (err != nil || u.Scheme != "https" ||
			!(u.Hostname() == "cursor.sh" || strings.HasSuffix(u.Hostname(), ".cursor.sh"))) {
			continue
		}
		if c.APIKeyExpiresAtMs > 0 && time.UnixMilli(int64(c.APIKeyExpiresAtMs)).Before(now) {
			continue
		}
		out = append(out, t3Credential{instance: inst, apiKey: strings.TrimSpace(c.APIKey), email: c.Email})
	}
	return out
}

func hasT3Credentials(env *core.Env) bool {
	if strings.EqualFold(idekit.Opt(env, "t3"), "off") {
		return false
	}
	userdata := t3UserData(env)
	for _, inst := range t3Instances(userdata) {
		if idekit.Exists(t3CredentialPath(userdata, inst)) {
			return true
		}
	}
	return false
}

// t3Sessions exchanges each T3 Code API key for a session. A key that fails is
// logged and skipped, so one signed-out instance doesn't hide the others.
func t3Sessions(ctx context.Context, env *core.Env) []session {
	var out []session
	for _, c := range t3Credentials(env) {
		s, err := apiKeySession(ctx, env, c.apiKey, "t3:"+c.instance)
		if err != nil {
			idekit.Logf(env, "cursor: T3 Code instance %s: %v", c.instance, err)
			continue
		}
		s.email = firstNonEmpty(s.email, c.email)
		out = append(out, s)
	}
	return out
}
