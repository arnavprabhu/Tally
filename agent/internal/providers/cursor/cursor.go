// Package cursor reports Cursor plan usage (cursor.com usage-summary) and per-model
// token usage (dashboard usage events) using the Cursor.app session that is already
// stored on disk (state.vscdb `cursorAuth/accessToken`), the cursor-agent CLI login
// (~/.config/cursor/auth.json), or a cookie, access token or Cursor API key the user
// gives `tally keys set cursor`. An API key (the CURSOR_API_KEY that cursor-agent and
// T3 Code sign in with) is exchanged for an access token on every sync.
// Port of CodexBar Providers/Cursor. Tokens are never refreshed or written.
package cursor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "cursor"

var (
	baseURL = "https://cursor.com"
	apiBase = "https://api2.cursor.sh"
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Grok Build (Cursor)",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			EnvKeys:     []string{"CURSOR_COOKIE", "CURSOR_API_KEY"},
			DefaultOn:   true,
			Description: "Grok Build (formerly Cursor) plan usage (included/auto/API %, on-demand $) and per-model token usage, for every signed-in account",
			// 1: also reads every T3 Code Grok Build account (via api2.cursor.sh).
			Rescan: 1,
			Docs:   "Reads Cursor.app's session from state.vscdb, the cursor-agent login and each T3 Code Grok Build instance's API key (option t3=off to skip); or `tally keys set cursor` with a Cursor API key (CURSOR_API_KEY) or a cursor.com Cookie header",
		},
		DetectFn:  detect,
		CollectFn: collect,
	})
}

func dbPath(env *core.Env) string {
	return filepath.Join(idekit.AppSupport(env, "Cursor"), "User", "globalStorage", "state.vscdb")
}

func agentAuthPath(env *core.Env) string {
	return filepath.Join(idekit.ConfigHome(env), "cursor", "auth.json")
}

func detect(env *core.Env) bool {
	return idekit.HasKey(env) || idekit.AnyExists(dbPath(env), agentAuthPath(env)) || hasT3Credentials(env)
}

// session is a resolved cursor.com credential.
type session struct {
	cookie     string // cursor.com session cookie (app / cursor-agent / manual cookie)
	bearer     string // or: an access token for api2.cursor.sh (from a Cursor API key)
	email      string // from local cache / JWT, may be ""
	subject    string // JWT sub, may be ""
	membership string // cached stripe membership type, may be ""
	source     string
}

// cookieFromToken builds the WorkosCursorSessionToken cookie CodexBar derives from
// an app access token. Returns "" when the token is unusable (expired / no sub).
func cookieFromToken(tok string, now time.Time) (cookie, sub, email string) {
	claims, err := idekit.JWTClaims(tok)
	if err != nil {
		return "", "", ""
	}
	sub = idekit.Str(claims["sub"])
	parts := strings.Split(sub, "|")
	userID := parts[len(parts)-1]
	if userID == "" {
		return "", "", ""
	}
	for _, r := range userID {
		if !(r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "", "", ""
		}
	}
	if exp := idekit.JWTExpiry(tok); exp.IsZero() || exp.Sub(now) < time.Minute {
		return "", "", ""
	}
	email = idekit.Str(claims["email"])
	return "WorkosCursorSessionToken=" + userID + "%3A%3A" + tok, sub, email
}

// exchangeAPIKey trades a Cursor user API key for an access token, as cursor-agent and
// T3 Code do (POST api2.cursor.sh/auth/exchange_user_api_key with the key as bearer).
func exchangeAPIKey(ctx context.Context, env *core.Env, key string) (string, error) {
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := idekit.JSON(ctx, env, idekit.Request{
		Method: "POST",
		URL:    apiBase + "/auth/exchange_user_api_key",
		Header: map[string]string{"Authorization": "Bearer " + key},
		Body:   map[string]any{},
	}, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("API key exchange returned no access token")
	}
	return out.AccessToken, nil
}

// resolveSessions lists the usable credentials, best first. A manual credential is
// authoritative: when it is set, nothing else is tried; err says why it is unusable.
func resolveSessions(ctx context.Context, env *core.Env) ([]session, error) {
	now := idekit.Now(env)
	var out []session
	if raw := idekit.Key(env); raw != "" {
		if idekit.LooksLikeCookie(raw) {
			return []session{{cookie: idekit.CookieHeader(raw, "WorkosCursorSessionToken"), source: "manual"}}, nil
		}
		tok := idekit.BearerToken(raw)
		if _, err := idekit.JWTClaims(tok); err != nil {
			// Not a JWT: a Cursor API key.
			s, err := apiKeySession(ctx, env, tok, "manual")
			if err != nil {
				return nil, fmt.Errorf("exchanging the Cursor API key: %w", err)
			}
			return []session{s}, nil
		}
		if c, sub, email := cookieFromToken(tok, now); c != "" {
			return []session{{cookie: c, subject: sub, email: email, source: "manual"}}, nil
		}
		return nil, fmt.Errorf("the configured credential is expired or not a Cursor token")
	}
	if vals, err := idekit.ReadItemTable(dbPath(env),
		"cursorAuth/accessToken", "cursorAuth/cachedEmail", "cursorAuth/stripeMembershipType"); err == nil {
		if c, sub, email := cookieFromToken(vals["cursorAuth/accessToken"], now); c != "" {
			if e := vals["cursorAuth/cachedEmail"]; e != "" {
				email = e
			}
			out = append(out, session{cookie: c, subject: sub, email: email,
				membership: vals["cursorAuth/stripeMembershipType"], source: "app"})
		}
	}
	if data, err := os.ReadFile(agentAuthPath(env)); err == nil {
		var a struct {
			AccessToken string `json:"accessToken"`
		}
		if json.Unmarshal(data, &a) == nil {
			if c, sub, email := cookieFromToken(a.AccessToken, now); c != "" {
				out = append(out, session{cookie: c, subject: sub, email: email, source: "cursor-agent"})
			}
		}
	}
	out = append(out, t3Sessions(ctx, env)...)
	return out, nil
}

func get(ctx context.Context, env *core.Env, cookie, path string, out any) error {
	return idekit.JSON(ctx, env, idekit.Request{
		URL:    baseURL + path,
		Header: map[string]string{"Cookie": cookie},
	}, out)
}

func post(ctx context.Context, env *core.Env, cookie, path string, body any, out any) error {
	return idekit.JSON(ctx, env, idekit.Request{
		Method: "POST",
		URL:    baseURL + path,
		Header: map[string]string{"Cookie": cookie, "Origin": baseURL},
		Body:   body,
	}, out)
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	sessions, err := resolveSessions(ctx, env)
	if err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	if len(sessions) == 0 {
		return nil, idekit.Errf(id, "no usable Cursor session (sign in to Cursor.app, run `cursor-agent login`, or `tally keys set cursor`): %v", idekit.ErrNoCredential)
	}
	// Every account is reported. Sessions for an account already collected (the app and
	// cursor-agent are often the same login) are skipped; a rejected one falls through
	// to the next session.
	out := &core.Result{}
	done := map[string]bool{}
	var errs []error
	var lastAuthErr error
	collected := 0
	for _, s := range sessions {
		if s.subject != "" && done[s.subject] {
			continue
		}
		res, err := collectWith(ctx, env, s)
		if err != nil && idekit.IsUnauthorized(err) {
			lastAuthErr = err
			idekit.Logf(env, "cursor: %s session rejected, trying next", s.source)
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.source, err))
		}
		if res == nil {
			continue
		}
		collected++
		if s.subject != "" {
			done[s.subject] = true
		}
		out.Accounts = append(out.Accounts, res.Accounts...)
		out.Limits = append(out.Limits, res.Limits...)
		out.Events = append(out.Events, res.Events...)
		out.Replace = out.Replace || res.Replace
	}
	if collected == 0 {
		if len(errs) == 0 && lastAuthErr != nil {
			errs = append(errs, lastAuthErr)
		}
		return nil, idekit.Errf(id, "%v", errors.Join(errs...))
	}
	if len(errs) > 0 {
		return out, idekit.Errf(id, "%v", errors.Join(errs...))
	}
	return out, nil
}

func collectWith(ctx context.Context, env *core.Env, s session) (*core.Result, error) {
	var summary UsageSummary
	var me struct {
		Email string `json:"email"`
		Sub   string `json:"sub"`
		Name  string `json:"name"`
	}
	if s.bearer != "" {
		var p periodUsage
		if err := rpc(ctx, env, s.bearer, "GetCurrentPeriodUsage", &p); err != nil {
			return nil, err
		}
		summary = p.summary()
		_ = rpc(ctx, env, s.bearer, "GetMe", &me)
	} else {
		if err := get(ctx, env, s.cookie, "/api/usage-summary", &summary); err != nil {
			return nil, err
		}
		_ = get(ctx, env, s.cookie, "/api/auth/me", &me)
	}
	email := firstNonEmpty(me.Email, s.email)
	sub := firstNonEmpty(me.Sub, s.subject)

	var unified *UnifiedUsage
	var legacy *LegacyUsage
	if s.bearer != "" {
		// api2 reports the plan percentages only (no legacy / unified detail).
	} else if summary.unified() {
		var u UnifiedUsage
		if get(ctx, env, s.cookie, "/api/dashboard/v2/usage-status?scope=user", &u) == nil {
			unified = &u
		}
	} else if sub != "" {
		var l LegacyUsage
		if get(ctx, env, s.cookie, "/api/usage?user="+url.QueryEscape(sub), &l) == nil {
			legacy = &l
		}
	}

	b := idekit.NewBuilder(id)
	membership := firstNonEmpty(summary.MembershipType, s.membership)
	plan, price := planFor(membership)
	billing := core.BillingSubscription
	if strings.EqualFold(membership, "free") || membership == "" {
		billing = core.BillingFree
		if membership == "" {
			billing = core.BillingUnknown
		}
	}
	b.Account(firstNonEmpty(sub, email), email, plan, billing, price)
	summaryLimits(b, &summary, legacy, unified, idekit.Now(env))
	res := b.Result()

	if !strings.EqualFold(idekit.Opt(env, "events"), "off") {
		events, err := fetchEvents(ctx, env, s, b.AccountKey)
		if err != nil {
			idekit.Logf(env, "cursor: usage events unavailable: %v", err)
		} else if len(events) > 0 {
			res.Events = events
			res.Replace = true
		}
	}
	return res, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
