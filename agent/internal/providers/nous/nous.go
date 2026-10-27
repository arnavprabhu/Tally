// Package nous ports CodexBar's Nous Portal provider (Resources/Plugins/nous.js +
// NousSettingsReader.swift) and extends it with what Hermes Agent itself reads from
// <portal>/api/oauth/account (hermes_cli/nous_account.py): subscription plan, tier and
// monthly charge, subscription / rollover / top-up credits, usage-window plan gauges
// (daily / weekly / monthly / top-tier allowances), and per-member org spend caps.
//
// The access token comes from NOUS_PORTAL_ACCESS_TOKEN / `tally keys set nous`, or
// read-only from Hermes Agent logins: <home>/auth.json for every Hermes home (~/.hermes,
// $HERMES_HOME, <root>/profiles/<name>) and the cross-profile shared store
// (<root>/shared/nous_auth.json or $HERMES_SHARED_AUTH_DIR). The longest-lived unexpired
// token wins. Tally never refreshes it (Nous refresh tokens are single-use).
package nous

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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
			Description: "Nous Portal subscription plan, credits, usage-window limits and top-up balance",
			Docs:        "uses the Hermes Agent Nous login (~/.hermes/auth.json, profiles, shared/nous_auth.json); or tally keys set nous / NOUS_PORTAL_ACCESS_TOKEN",
		},
		DetectFn: func(env *core.Env) bool {
			if apikit.Key(env) != "" {
				return true
			}
			// Hermes may be logged in to other providers only; require a Nous credential.
			for _, p := range authFiles(env) {
				if data, err := os.ReadFile(p); err == nil && len(data) < 1<<20 && len(parseAuthFile(data)) > 0 {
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
	guest     bool   // Hermes anonymous (free-tier) identity
	tier      string // account_tier stored by Hermes
}

/* ───────── Hermes homes ───────── */

// hermesRoots returns the Hermes homes to read auth.json from and the roots whose shared/
// dir holds the cross-profile Nous store (mirrors hermes_constants.get_default_hermes_root).
func hermesRoots(env *core.Env) (homes, roots []string) {
	native := filepath.Join(apikit.Home(env), ".hermes"+strings.TrimSpace(os.Getenv("HERMES_DATA_DIR_SUFFIX")))
	if h := apikit.Setting(env, "hermes_home", "HERMES_HOME"); h != "" {
		h = filepath.Clean(apikit.ExpandHome(env, h))
		homes = append(homes, h)
		if filepath.Base(filepath.Dir(h)) == "profiles" {
			roots = append(roots, filepath.Dir(filepath.Dir(h)))
		} else {
			roots = append(roots, h)
		}
	}
	roots = append(roots, native)
	for _, r := range roots {
		homes = append(homes, r)
		if ents, err := os.ReadDir(filepath.Join(r, "profiles")); err == nil {
			for _, e := range ents {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					homes = append(homes, filepath.Join(r, "profiles", e.Name()))
				}
			}
		}
	}
	return dedupe(homes), dedupe(roots)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func authFiles(env *core.Env) []string {
	homes, roots := hermesRoots(env)
	var out []string
	for _, h := range homes {
		out = append(out, filepath.Join(h, "auth.json"))
	}
	if d := strings.TrimSpace(os.Getenv("HERMES_SHARED_AUTH_DIR")); d != "" {
		out = append(out, filepath.Join(apikit.ExpandHome(env, d), "nous_auth.json"))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "shared", "nous_auth.json"))
	}
	return dedupe(out)
}

/* ───────── credentials ───────── */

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
	// The override receives the bearer token too, so it gets the same host allowlist.
	if p := normalizePortal(apikit.Setting(env, "portal_url", "NOUS_PORTAL_BASE_URL", "HERMES_PORTAL_BASE_URL")); p != "" && trusted(p) {
		return p
	}
	if p := normalizePortal(stored); p != "" && trusted(p) {
		return p
	}
	return defaultPortal
}

func storedCred(m map[string]any) *credential {
	tok := apikit.Clean(apikit.Str(m["access_token"]))
	guest := apikit.Str(m["auth_method"]) == "anonymous"
	if tok == "" && guest {
		// A guest without free inference keeps a connectors-only token (anon_auth.held_connectors_token).
		if c := storedCred(apikit.Obj(m["connectors_token"])); c != nil {
			c.guest, c.tier = true, apikit.Str(m["account_tier"])
			return c
		}
	}
	if tok == "" {
		return nil
	}
	c := &credential{token: tok, portal: apikit.Str(m["portal_base_url"]), expiresAt: apikit.ParseTimePtr(apikit.Str(m["expires_at"])),
		guest: guest, tier: apikit.Str(m["account_tier"])}
	if c.expiresAt == nil {
		c.expiresAt = jwtExpiry(tok)
	}
	return c
}

// parseAuthFile returns every Nous credential in one auth file, best first: providers.nous,
// then OAuth entries of credential_pool.nous[] (ranked like Hermes' pool), or a bare state
// object (the shared nous_auth.json). Expiry is not judged here: Hermes refreshes the pool
// and the primary login independently, so an expired providers.nous must not hide a live
// pool token; resolve picks the first usable candidate.
func parseAuthFile(data []byte) []*credential {
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return nil
	}
	var out []*credential
	if c := storedCred(apikit.Obj(apikit.Path(root, "providers", "nous"))); c != nil {
		out = append(out, c)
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
			// Opaque inference keys (auth_type api_key, no refresh token) cannot read the
			// account API; Hermes reports them as "portal_oauth_missing" too.
			if at := strings.ToLower(apikit.Str(m["auth_type"])); !strings.HasPrefix(at, "oauth") && apikit.Str(m["refresh_token"]) == "" {
				continue
			}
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
		for _, x := range cs {
			out = append(out, x.c)
		}
	}
	if root["providers"] != nil || root["credential_pool"] != nil {
		return out // a Hermes auth store; empty when it holds no Nous login
	}
	if c := storedCred(root); c != nil {
		out = append(out, c)
	}
	return out
}

func expired(c *credential, now time.Time) bool {
	return c.expiresAt != nil && c.expiresAt.Sub(now) <= expirySkew
}

// readSmall reads path, refusing files larger than limit without loading them.
func readSmall(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: file too large", filepath.Base(path))
	}
	return data, nil
}

func resolve(env *core.Env, now time.Time) (*credential, error) {
	if k := apikit.Key(env); k != "" {
		c := &credential{token: k, portal: portalFor(env, ""), expiresAt: jwtExpiry(k)}
		if expired(c, now) {
			return nil, fmt.Errorf("nous: configured access token has expired")
		}
		return c, nil
	}
	sawExpired := false
	var best *credential
	for _, p := range authFiles(env) {
		data, err := readSmall(p, 1<<20)
		if err != nil {
			continue
		}
		// Within a file the first unexpired candidate wins (primary, then pool ranking).
		var c *credential
		for _, cand := range parseAuthFile(data) {
			if expired(cand, now) {
				sawExpired = true
				continue
			}
			c = cand
			break
		}
		if c == nil {
			continue
		}
		// The shared store is rewritten on every refresh while a profile's copy can lag:
		// prefer the longest-lived token; unknown expiry ranks last.
		if best == nil || (c.expiresAt != nil && (best.expiresAt == nil || c.expiresAt.After(*best.expiresAt))) {
			best = c
		}
	}
	if best != nil {
		best.portal = portalFor(env, best.portal)
		return best, nil
	}
	if sawExpired {
		return nil, fmt.Errorf("nous: Hermes login expired — run `hermes` to refresh it")
	}
	return nil, fmt.Errorf("nous: no Nous Portal token — log in with Hermes Agent (`hermes auth add nous`) or run `tally keys set nous`")
}

/* ───────── account API ───────── */

// gaugeWindows maps Portal usage-window gauge ids (hermes agent/usage_gauges.py) to windows.
var gaugeWindows = map[string][2]string{
	"day":      {"daily", "Daily usage"},
	"week":     {"weekly", "Weekly usage"},
	"month":    {"monthly", "Monthly usage"},
	"top_tier": {"monthly_top_tier", "Large models (monthly)"},
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	cr, err := resolve(env, r.Now())
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Nous Portal", apikit.Bearer(cr.token))
	resp, err := c.Get(ctx, cr.portal+"/api/oauth/account", map[string]string{"Accept": "application/json"})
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
	window := apikit.Obj(root["usage_window"])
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
	rollover, hasRollover := apikit.Num(sub["rollover_credits"])
	charge, hasCharge := apikit.Num(sub["monthly_charge"])
	if !hasCharge {
		charge, hasCharge = apikit.Num(access["subscription_monthly_charge"])
	}
	gauges := apikit.Arr(window["gauges"])
	capUSD, hasCap := apikit.Num(access["member_spend_cap_usd"])
	if len(sub) == 0 && len(access) == 0 && len(gauges) == 0 && !hasPurchased {
		return fmt.Errorf("nous: account response had no subscription or credit data")
	}
	renewal := apikit.ParseTimePtr(apikit.Str(sub["current_period_end"]))

	/* account */
	email := apikit.Str(user["email"])
	label := email
	if label == "" {
		label = apikit.Str(org["name"])
	}
	tier := strings.ToLower(strings.TrimSpace(apikit.Str(root["account_tier"])))
	if tier == "" {
		tier = strings.ToLower(strings.TrimSpace(apikit.Str(user["account_tier"])))
	}
	if tier == "" {
		tier = strings.ToLower(strings.TrimSpace(cr.tier))
	}
	plan := apikit.Str(sub["plan"])
	subTier, hasTier := apikit.Num(sub["tier"])
	if !hasTier {
		subTier, hasTier = apikit.Num(access["subscription_tier"])
	}
	active, hasActive := apikit.Bool(access["has_active_subscription"])
	paidSub, hasPaidSub := apikit.Bool(access["active_subscription_is_paid"])
	if plan == "" && hasTier && subTier > 0 && (!hasActive || active) {
		plan = fmt.Sprintf("Tier %d", int(subTier))
	}
	if plan == "" && hasActive && active {
		plan = "Subscription"
	}
	billing := core.BillingAPI // pay-as-you-go credits only
	switch {
	case tier == "anonymous" || (cr.guest && plan == ""):
		billing = core.BillingFree
		if plan == "" {
			plan = "Free (guest)"
		}
	case hasActive && active && hasPaidSub && !paidSub && (!hasCharge || charge <= 0):
		billing = core.BillingFree // an unpaid (free) plan
	case plan != "" || (hasMonthly && monthly > 0) || (hasCharge && charge > 0) || len(gauges) > 0:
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
	if hasCharge && charge > 0 {
		r.SetPlan("", charge)
	}

	/* limits */
	taken := map[string]bool{}
	for _, g := range gauges {
		m := apikit.Obj(g)
		gid := apikit.Str(m["id"])
		bp, ok := apikit.Num(m["used_bp"])
		if gid == "" || !ok || bp < 0 || bp > 10000 {
			continue // same validation as Hermes' parse_gauges
		}
		name, glabel := "window_"+gid, apikit.Str(m["label"])
		if w, ok := gaugeWindows[gid]; ok {
			name = w[0]
			if glabel == "" || glabel == gid {
				glabel = w[1]
			}
		}
		if glabel == "" {
			glabel = gid
		}
		if taken[name] {
			continue
		}
		taken[name] = true
		var resets *time.Time
		if ms, ok := apikit.Num(m["resets_at_ms"]); ok && ms > 0 {
			t := time.UnixMilli(int64(ms)).UTC()
			resets = &t
		}
		r.Percent(name, glabel, bp/100, resets)
	}
	if hasMonthly && monthly > 0 && hasRemaining {
		name := "monthly"
		if taken[name] {
			name = "monthly_credits"
		}
		used := monthly - max(0, remaining)
		r.Window(name, "Subscription credits", max(0, used), monthly, "usd", renewal)
	}
	if hasRollover && rollover > 0 {
		r.Balance("credits_rollover", "Rollover credits", rollover, "usd")
	}
	if hasPurchased {
		r.Balance("credits", "Top-up credits", purchased, "usd")
	}
	if hasTotal {
		r.Balance("credits_total", "Total usable credits", total, "usd")
	}
	if hasCap && capUSD > 0 {
		spent, ok := apikit.Num(access["member_spend_usd"])
		if !ok {
			if left, ok2 := apikit.Num(access["member_spend_cap_remaining_usd"]); ok2 {
				spent, ok = capUSD-left, true
			}
		}
		if ok {
			r.Window("member_spend_cap", "Org member spend cap", max(0, spent), capUSD, "usd", nil)
		}
	}
	return nil
}
