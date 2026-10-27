// Package groq ports CodexBar's Groq provider (console path): per-model daily
// spend, tokens and requests from the console platform API
// (api.groq.com/platform/v1/organizations/{org}/activity). Authentication uses the
// console's long-lived Stytch session token (`stytch_session` cookie), exchanged on
// every sync for a short-lived session JWT at Groq's Stytch B2B endpoint — exactly
// what console.groq.com does. A raw session JWT (GROQ_SESSION_JWT) also works but
// expires within minutes. Standard Groq API keys (gsk_…) expose no usage data.
package groq

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const (
	id                 = "groq"
	defaultStytchToken = "public-token-live-58df57a9-a1f5-4066-bc0c-2ff942db684f"
	defaultStytchURL   = "https://api.stytchb2b.groq.com"
	consoleOrigin      = "https://console.groq.com"
	defaultAPIURL      = "https://api.groq.com"
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Groq",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"GROQ_SESSION_TOKEN"},
			DefaultOn:   true,
			Description: "Groq per-model daily spend and tokens (console session)",
			Docs:        "tally keys set groq with the console.groq.com `stytch_session` cookie value (or GROQ_SESSION_TOKEN); API keys have no usage endpoint",
		},
		DetectFn: func(env *core.Env) bool {
			return apikit.Key(env) != "" || apikit.Setting(env, "session_jwt", "GROQ_SESSION_JWT") != ""
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	jwt := apikit.Setting(env, "session_jwt", "GROQ_SESSION_JWT")
	if session := apikit.Key(env); session != "" {
		if strings.HasPrefix(session, "gsk_") {
			return fmt.Errorf("groq: API keys (gsk_…) have no usage endpoint — store the console `stytch_session` cookie instead")
		}
		if v := apikit.CookieValue(apikit.NormalizeCookie(session), "stytch_session"); v != "" {
			session = v
		}
		if strings.Count(session, ".") == 2 && orgID(session) != "" {
			jwt = session
		} else {
			j, err := refreshJWT(ctx, env, session)
			if err != nil {
				return err
			}
			jwt = j
		}
	}
	if jwt == "" {
		return fmt.Errorf("groq: no console session configured — run `tally keys set groq`")
	}
	org := orgID(jwt)
	if org == "" {
		return fmt.Errorf("groq: session token is missing the organization claim")
	}
	api, err := override(env, defaultAPIURL, "api_url", "GROQ_API_URL")
	if err != nil {
		return err
	}
	now := r.Now()
	start := apikit.DayStart(now).AddDate(0, 0, -29)
	end := apikit.DayStart(now).AddDate(0, 0, 1)
	u := fmt.Sprintf("%s/platform/v1/organizations/%s/activity?start_date=%d&end_date=%d", api, url.PathEscape(org), start.Unix(), end.Unix())
	c := apikit.NewClient(env, "Groq", apikit.Bearer(jwt))
	var resp struct {
		Data []struct {
			OrganizationName             string   `json:"organization_name"`
			Model                        string   `json:"model"`
			Timestamp                    float64  `json:"timestamp"`
			NumRequests                  int      `json:"num_requests"`
			NContextTokensTotal          int64    `json:"n_context_tokens_total"`
			NNonCachedContextTokensTotal *int64   `json:"n_non_cached_context_tokens_total"`
			NGeneratedTokensTotal        int64    `json:"n_generated_tokens_total"`
			Cost                         *float64 `json:"cost"`
		} `json:"data"`
	}
	if err := c.GetJSON(ctx, u, nil, &resp); err != nil {
		if apikit.IsStatus(err, 401, 403) {
			return fmt.Errorf("groq: console session rejected — copy a fresh stytch_session cookie")
		}
		return err
	}
	label := ""
	for _, row := range resp.Data {
		if label == "" {
			label = row.OrganizationName
		}
	}
	r.SetAccount(id+":org:"+org, label, "", core.BillingAPI)
	for _, row := range resp.Data {
		t := apikit.UnixTime(row.Timestamp)
		tok := core.Tokens{Input: row.NContextTokensTotal, Output: row.NGeneratedTokensTotal}
		if row.NNonCachedContextTokensTotal != nil && *row.NNonCachedContextTokensTotal <= row.NContextTokensTotal {
			tok.CacheRead = row.NContextTokensTotal - *row.NNonCachedContextTokensTotal
			tok.Input = *row.NNonCachedContextTokensTotal
		}
		cost := 0.0
		if row.Cost != nil {
			cost = *row.Cost
		}
		r.Event(strings.TrimSpace(row.Model), t, tok, row.NumRequests, cost, core.SourceBillingAPI)
	}
	return nil
}

// refreshJWT exchanges the long-lived opaque session token for a session JWT.
func refreshJWT(ctx context.Context, env *core.Env, session string) (string, error) {
	pub := apikit.Setting(env, "stytch_public_token", "GROQ_STYTCH_PUBLIC_TOKEN")
	if pub == "" {
		pub = defaultStytchToken
	}
	base, err := override(env, defaultStytchURL, "stytch_url", "GROQ_STYTCH_URL")
	if err != nil {
		return "", err
	}
	sdk := base64.StdEncoding.EncodeToString([]byte(`{"app":{"identifier":"console.groq.com"},"sdk":{"identifier":"Stytch.js Javascript SDK","version":"5.43.0"}}`))
	c := apikit.NewClient(env, "Groq Stytch", map[string]string{
		"Authorization":     "Basic " + base64.StdEncoding.EncodeToString([]byte(pub+":"+session)),
		"Origin":            consoleOrigin,
		"X-SDK-Parent-Host": consoleOrigin,
		"X-SDK-Client":      sdk,
	})
	var out struct {
		Data *struct {
			SessionJWT string `json:"session_jwt"`
		} `json:"data"`
	}
	body := map[string]any{"session_token": session, "session_duration_minutes": 30}
	if err := c.PostJSON(ctx, base+"/sdk/v1/b2b/sessions/authenticate", body, nil, &out); err != nil {
		if apikit.IsStatus(err, 401, 403, 404) {
			return "", fmt.Errorf("groq: console session expired — copy a fresh stytch_session cookie")
		}
		return "", err
	}
	if out.Data == nil || strings.TrimSpace(out.Data.SessionJWT) == "" {
		return "", fmt.Errorf("groq: Stytch response missing session_jwt")
	}
	return strings.TrimSpace(out.Data.SessionJWT), nil
}

// override returns def or a configured host override (scheme://host only). Overrides
// receive the session JWT / Stytch session, so they must stay on groq.com over https
// (or be an exact loopback host); anything else is refused before any request.
func override(env *core.Env, def, opt, envVar string) (string, error) {
	raw := strings.TrimRight(apikit.Setting(env, opt, envVar), "/")
	if raw == "" {
		return def, nil
	}
	if err := safehttp.CheckOverride(raw, def); err != nil {
		return "", fmt.Errorf("groq: %s: %w", opt, err)
	}
	u, _ := url.Parse(raw)
	return u.Scheme + "://" + u.Host, nil
}

// orgID reads the routing claim (no signature verification; the API authenticates the token).
func orgID(jwt string) string {
	c := apikit.JWTClaims(jwt)
	if c == nil {
		return ""
	}
	if s := apikit.Str(apikit.Path(c, "https://groq.com/organization", "id")); s != "" {
		return s
	}
	if s := apikit.Str(apikit.Path(c, "https://stytch.com/organization", "slug")); s != "" {
		return s
	}
	return ""
}
