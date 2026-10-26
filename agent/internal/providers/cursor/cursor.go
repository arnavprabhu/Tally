// Package cursor reports Cursor plan usage (cursor.com usage-summary) and per-model
// token usage (dashboard usage events) using the Cursor.app session that is already
// stored on disk (state.vscdb `cursorAuth/accessToken`), the cursor-agent CLI login
// (~/.config/cursor/auth.json), or a cookie the user pastes via `tally keys set cursor`.
// Port of CodexBar Providers/Cursor. Tokens are never refreshed or written.
package cursor

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "cursor"

var baseURL = "https://cursor.com"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Cursor",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			EnvKeys:     []string{"CURSOR_COOKIE"},
			DefaultOn:   true,
			Description: "Cursor plan usage (included/auto/API %, on-demand $) and per-model token usage",
			Docs:        "Reads Cursor.app's session from state.vscdb (or cursor-agent login); or `tally keys set cursor` with a cursor.com Cookie header",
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
	return idekit.HasKey(env) || idekit.AnyExists(dbPath(env), agentAuthPath(env))
}

// session is a resolved cursor.com credential.
type session struct {
	cookie     string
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

func resolveSessions(env *core.Env) []session {
	now := idekit.Now(env)
	var out []session
	if raw := idekit.Key(env); raw != "" {
		if idekit.LooksLikeCookie(raw) {
			out = append(out, session{cookie: idekit.CookieHeader(raw, "WorkosCursorSessionToken"), source: "manual"})
		} else if c, sub, email := cookieFromToken(idekit.BearerToken(raw), now); c != "" {
			out = append(out, session{cookie: c, subject: sub, email: email, source: "manual"})
		}
		return out // a manual credential is authoritative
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
	return out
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
	sessions := resolveSessions(env)
	if len(sessions) == 0 {
		return nil, idekit.Errf(id, "no usable Cursor session (sign in to Cursor.app, run `cursor-agent login`, or `tally keys set cursor`): %v", idekit.ErrNoCredential)
	}
	var lastErr error
	for _, s := range sessions {
		res, err := collectWith(ctx, env, s)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !idekit.IsUnauthorized(err) {
			return res, err
		}
		idekit.Logf(env, "cursor: %s session rejected, trying next", s.source)
	}
	return nil, idekit.Errf(id, "%v", lastErr)
}

func collectWith(ctx context.Context, env *core.Env, s session) (*core.Result, error) {
	var summary UsageSummary
	if err := get(ctx, env, s.cookie, "/api/usage-summary", &summary); err != nil {
		return nil, err
	}
	var me struct {
		Email string `json:"email"`
		Sub   string `json:"sub"`
		Name  string `json:"name"`
	}
	_ = get(ctx, env, s.cookie, "/api/auth/me", &me)
	email := firstNonEmpty(me.Email, s.email)
	sub := firstNonEmpty(me.Sub, s.subject)

	var unified *UnifiedUsage
	var legacy *LegacyUsage
	if summary.unified() {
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
		events, err := fetchEvents(ctx, env, s.cookie, b.AccountKey)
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
