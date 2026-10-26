// Package nous ports CodexBar's Nous Portal provider (Resources/Plugins/nous.js +
// NousSettingsReader.swift): subscription and top-up credits from
// <portal>/api/oauth/account. The access token comes from NOUS_PORTAL_ACCESS_TOKEN
// / `tally keys set nous`, or read-only from the Hermes Agent login
// (~/.hermes/auth.json or ~/.hermes/shared/nous_auth.json). Tally never refreshes
// it (Nous refresh tokens are single-use).
package nous

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const (
	id            = "nous"
	defaultPortal = "https://portal.nousresearch.com"
	trustedSuffix = "nousresearch.com"
	expirySkew    = 60 * time.Second
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Nous Portal",
			Kinds:       []core.Kind{core.KindAPIKey, core.KindLocalAuth},
			EnvKeys:     []string{"NOUS_PORTAL_ACCESS_TOKEN"},
			DefaultOn:   true,
			Description: "Nous Portal subscription credits and top-up balance",
			Docs:        "uses the Hermes Agent login (~/.hermes/auth.json); or tally keys set nous / NOUS_PORTAL_ACCESS_TOKEN",
		},
		DetectFn: func(env *core.Env) bool {
			if apikit.Key(env) != "" {
				return true
			}
			// Hermes may be logged in to other providers only; require a Nous credential.
			for _, p := range authFiles(env) {
				if data, err := os.ReadFile(p); err == nil && len(data) < 1<<20 && parseAuthFile(data) != nil {
					return true
				}
			}
			return false
		},
		Fetch: fetch,
	})
}

type credential struct {
	token     string
	portal    string
	expiresAt *time.Time
}

func hermesHome(env *core.Env) string {
	if h := apikit.Setting(env, "hermes_home", "HERMES_HOME"); h != "" {
		return apikit.ExpandHome(env, h)
	}
	return filepath.Join(apikit.Home(env), ".hermes")
}

func authFiles(env *core.Env) []string {
	root := hermesHome(env)
	return []string{filepath.Join(root, "auth.json"), filepath.Join(root, "shared", "nous_auth.json")}
}

func jwtExpiry(token string) *time.Time {
	if c := apikit.JWTClaims(token); c != nil {
		if exp, ok := apikit.Num(c["exp"]); ok && exp > 0 {
			t := time.Unix(int64(exp), 0).UTC()
			return &t
		}
	}
	return nil
}

// normalizePortal accepts only bare https origins.
func normalizePortal(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return ""
	}
	return "https://" + u.Host
}

func trusted(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == trustedSuffix || strings.HasSuffix(h, "."+trustedSuffix)
}

func portalFor(env *core.Env, stored string) string {
	if p := normalizePortal(apikit.Setting(env, "portal_url", "NOUS_PORTAL_BASE_URL", "HERMES_PORTAL_BASE_URL")); p != "" {
		return p
	}
	if p := normalizePortal(stored); p != "" && trusted(p) {
		return p
	}
	return defaultPortal
}

func storedCred(m map[string]any) *credential {
	tok := apikit.Clean(apikit.Str(m["access_token"]))
	if tok == "" {
		return nil
	}
	c := &credential{token: tok, portal: apikit.Str(m["portal_base_url"]), expiresAt: apikit.ParseTimePtr(apikit.Str(m["expires_at"]))}
	if c.expiresAt == nil {
		c.expiresAt = jwtExpiry(tok)
	}
	return c
}

// parseAuthFile accepts providers.nous, credential_pool.nous[] or a bare state object.
func parseAuthFile(data []byte) *credential {
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return nil
	}
	if c := storedCred(apikit.Obj(apikit.Path(root, "providers", "nous"))); c != nil {
		return c
	}
	if pool := apikit.Arr(apikit.Path(root, "credential_pool", "nous")); len(pool) > 0 {
		type cand struct {
			c              *credential
			agentExp, accE float64
			prio           float64
		}
		var cs []cand
		for _, e := range pool {
			m := apikit.Obj(e)
			c := storedCred(m)
			if c == nil {
				continue
			}
			x := cand{c: c, prio: apikit.F(m["priority"])}
			if t := apikit.ParseTimePtr(apikit.Str(m["agent_key_expires_at"])); t != nil {
				x.agentExp = float64(t.Unix())
			}
			if c.expiresAt != nil {
				x.accE = float64(c.expiresAt.Unix())
			}
			cs = append(cs, x)
		}
		sort.SliceStable(cs, func(i, j int) bool {
			if cs[i].agentExp != cs[j].agentExp {
				return cs[i].agentExp > cs[j].agentExp
			}
			if cs[i].accE != cs[j].accE {
				return cs[i].accE > cs[j].accE
			}
			return cs[i].prio < cs[j].prio
		})
		if len(cs) > 0 {
			return cs[0].c
		}
	}
	return storedCred(root)
}

func resolve(env *core.Env, now time.Time) (*credential, error) {
	if k := apikit.Key(env); k != "" {
		c := &credential{token: k, portal: portalFor(env, ""), expiresAt: jwtExpiry(k)}
		if c.expiresAt != nil && c.expiresAt.Sub(now) <= expirySkew {
			return nil, fmt.Errorf("nous: configured access token has expired")
		}
		return c, nil
	}
	sawExpired := false
	for _, p := range authFiles(env) {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		c := parseAuthFile(data)
		if c == nil {
			continue
		}
		if c.expiresAt != nil && c.expiresAt.Sub(now) <= expirySkew {
			sawExpired = true
			continue
		}
		c.portal = portalFor(env, c.portal)
		return c, nil
	}
	if sawExpired {
		return nil, fmt.Errorf("nous: Hermes login expired — run `hermes` to refresh it")
	}
	return nil, fmt.Errorf("nous: no Nous Portal token — log in with Hermes Agent or run `tally keys set nous`")
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	cr, err := resolve(env, r.Now())
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Nous Portal", apikit.Bearer(cr.token))
	resp, err := c.Get(ctx, cr.portal+"/api/oauth/account", nil)
	if err != nil {
		if apikit.IsStatus(err, 401) {
			return fmt.Errorf("nous: Nous Portal rejected the access token — run `hermes` to refresh your login")
		}
		return err
	}
	v, err := resp.Any()
	root := apikit.Obj(v)
	if err != nil || root == nil {
		return fmt.Errorf("nous: invalid account response")
	}
	if root["error"] != nil {
		return fmt.Errorf("nous: account endpoint reported an error")
	}
	sub := apikit.Obj(root["subscription"])
	access := apikit.Obj(root["paid_service_access"])
	user := apikit.Obj(root["user"])
	org := apikit.Obj(root["organisation"])
	monthly, hasMonthly := apikit.Num(sub["monthly_credits"])
	remaining, hasRemaining := apikit.Num(sub["credits_remaining"])
	if !hasRemaining {
		remaining, hasRemaining = apikit.Num(access["subscription_credits_remaining"])
	}
	purchased, hasPurchased := apikit.Num(root["purchased_credits_remaining"])
	if !hasPurchased {
		purchased, hasPurchased = apikit.Num(access["purchased_credits_remaining"])
	}
	total, hasTotal := apikit.Num(access["total_usable_credits"])
	_, hasRollover := apikit.Num(sub["rollover_credits"])
	if !hasMonthly && !hasRemaining && !hasPurchased && !hasTotal && !hasRollover {
		return fmt.Errorf("nous: account response had no credit amounts")
	}
	renewal := apikit.ParseTimePtr(apikit.Str(sub["current_period_end"]))

	email := apikit.Str(user["email"])
	label := email
	if label == "" {
		label = apikit.Str(org["name"])
	}
	plan := apikit.Str(sub["plan"])
	if plan == "" {
		if b, ok := apikit.Bool(access["has_active_subscription"]); ok && b {
			plan = "Subscription"
		}
	}
	billing := core.BillingAPI
	if plan != "" || (hasMonthly && monthly > 0) {
		billing = core.BillingSubscription
	}
	rawID := email
	if rawID == "" {
		rawID = apikit.Str(user["id"])
	}
	if rawID == "" {
		r.SetKeyAccount(cr.token, plan, billing)
	} else {
		r.SetAccount(rawID, label, plan, billing)
	}

	if hasMonthly && monthly > 0 && hasRemaining {
		used := monthly - max(0, remaining)
		r.Window("monthly", "Subscription credits", max(0, used), monthly, "usd", renewal)
	}
	if hasPurchased {
		r.Balance("credits", "Top-up credits", purchased, "usd")
	}
	if hasTotal {
		r.Balance("credits_total", "Total usable credits", total, "usd")
	}
	return nil
}
