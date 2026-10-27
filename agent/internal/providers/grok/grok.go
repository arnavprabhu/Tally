// Package grok ports CodexBar's Grok (SuperGrok / Grok Build CLI) provider, bearer
// path: credits usage from the Grok CLI billing proxy
// (cli-chat-proxy.grok.com/v1/billing?format=credits) and the plan tier from
// /v1/settings. The bearer comes from `tally keys set grok` / GROK_OAUTH_TOKEN, or
// from the non-expired token `grok login` caches in ~/.grok/auth.json (read-only;
// Tally never refreshes it).
package grok

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "grok"

var (
	billingURL  = "https://cli-chat-proxy.grok.com/v1/billing?format=credits"
	settingsURL = "https://cli-chat-proxy.grok.com/v1/settings"
)

const (
	oidcScopePrefix    = "https://auth.x.ai::"
	legacySessionScope = "https://accounts.x.ai/sign-in"
)

func init() {
	core.Register(&provider{api: &apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Grok (SuperGrok)",
			Kinds:       []core.Kind{core.KindAPIKey, core.KindLocalAuth, core.KindLocalLogs},
			EnvKeys:     []string{"GROK_OAUTH_TOKEN"},
			DefaultOn:   true,
			Description: "SuperGrok / Grok Build credits usage window, prepaid balance and Grok CLI token usage",
			Docs:        "uses ~/.grok/auth.json from `grok login` (or tally keys set grok / GROK_OAUTH_TOKEN) for credits, and ~/.grok/sessions for per-turn token usage",
		},
		DetectFn: func(env *core.Env) bool {
			if apikit.Key(env) != "" {
				return true
			}
			_, err := os.Stat(authFile(env))
			return err == nil
		},
		Fetch: fetch,
	}})
}

// provider adds local Grok CLI session usage (sessions.go) to the credits API data.
type provider struct{ api *apikit.Provider }

func (p *provider) Info() core.Info { return p.api.Meta }

func (p *provider) Detect(env *core.Env) bool {
	return p.api.Detect(env) || kit.IsDir(sessionsDir(env))
}

func (p *provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res, err := p.api.Collect(ctx, env)
	if res == nil {
		res = &core.Result{}
	}
	evs := sessionEvents(env)
	if len(evs) == 0 {
		return res, err
	}
	// Book the usage on the same account as the credits; without a working API call,
	// derive it from the cached login so usage still lands on the right account.
	var acct core.Account
	if len(res.Accounts) > 0 {
		acct = res.Accounts[0]
	} else if apikit.Key(env) == "" {
		if cr, e := loadAuthFile(authFile(env)); e == nil && accountRawID(cr) != "" {
			acct = core.Account{Provider: id, AccountKey: core.AccountKey(accountRawID(cr)), Label: cr.email,
				PlanName: "SuperGrok", BillingMode: core.BillingSubscription}
			res.Accounts = append(res.Accounts, acct)
		}
	}
	for i := range evs {
		evs[i].AccountKey = acct.AccountKey
	}
	res.Events = append(res.Events, evs...)
	// Local turns are increments read from disk, not vendor totals.
	res.Replace = false
	return res, err
}

// accountRawID is the identity SetAccount hashes for a cached login ("" if unknown).
func accountRawID(cr *creds) string {
	switch {
	case cr.email != "":
		return cr.email
	case cr.userID != "":
		return id + ":user:" + cr.userID
	}
	return ""
}

type creds struct {
	token     string
	email     string
	userID    string
	authMode  string
	expiresAt *time.Time
}

func authFile(env *core.Env) string {
	home := apikit.Setting(env, "grok_home", "GROK_HOME")
	if home == "" {
		home = filepath.Join(apikit.Home(env), ".grok")
	}
	return filepath.Join(apikit.ExpandHome(env, home), "auth.json")
}

// loadAuthFile reads the preferred entry (OIDC SuperGrok scope, else legacy session).
func loadAuthFile(path string) (*creds, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("grok: auth.json is not a JSON object")
	}
	var oidc, legacy map[string]any
	for scope, raw := range root {
		var e map[string]any
		if json.Unmarshal(raw, &e) != nil || apikit.Str(e["key"]) == "" {
			continue
		}
		if strings.HasPrefix(scope, oidcScopePrefix) {
			oidc = e
		} else if scope == legacySessionScope || strings.Contains(scope, "/sign-in") {
			legacy = e
		}
	}
	e := oidc
	if e == nil {
		e = legacy
	}
	if e == nil {
		return nil, fmt.Errorf("grok: auth.json contains no access token — run `grok login`")
	}
	return &creds{
		token:     apikit.Str(e["key"]),
		email:     apikit.Str(e["email"]),
		userID:    apikit.Str(e["user_id"]),
		authMode:  apikit.Str(e["auth_mode"]),
		expiresAt: apikit.ParseTimePtr(apikit.Str(e["expires_at"])),
	}, nil
}

// planPrice is the published monthly price for known tiers (USD).
var planPrice = map[string]float64{"SuperGrok": 30, "SuperGrok Heavy": 300}

func planName(raw string) string {
	t := strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		}
	}
	switch b.String() {
	case "":
		return ""
	case "supergrokheavy", "heavy":
		return "SuperGrok Heavy"
	case "supergrok":
		return "SuperGrok"
	}
	return t
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	var cr *creds
	if k := apikit.Key(env); k != "" {
		if strings.HasPrefix(k, "xai-") {
			return fmt.Errorf("grok: xAI management/API keys are not SuperGrok credentials — use the xai provider")
		}
		cr = &creds{token: strings.TrimPrefix(k, "Bearer ")}
	} else {
		c, err := loadAuthFile(authFile(env))
		if err != nil {
			return err
		}
		cr = c
	}
	if cr.expiresAt != nil && !r.Now().Before(*cr.expiresAt) {
		return fmt.Errorf("grok: cached login expired — run `grok login` to refresh it")
	}
	switch raw := accountRawID(cr); {
	case cr.email != "":
		r.SetAccount(raw, cr.email, "SuperGrok", core.BillingSubscription)
	case raw != "":
		r.SetAccount(raw, "", "SuperGrok", core.BillingSubscription)
	default:
		r.SetKeyAccount(cr.token, "SuperGrok", core.BillingSubscription)
	}
	c := apikit.NewClient(env, "Grok", map[string]string{
		"Authorization":    "Bearer " + cr.token,
		"x-xai-token-auth": "xai-grok-cli",
	})
	var resp struct {
		SubscriptionTier string `json:"subscriptionTier"`
		Config           *struct {
			CreditUsagePercent *float64 `json:"creditUsagePercent"`
			CurrentPeriod      *struct {
				Start string `json:"start"`
				End   string `json:"end"`
			} `json:"currentPeriod"`
			BillingPeriodStart string `json:"billingPeriodStart"`
			BillingPeriodEnd   string `json:"billingPeriodEnd"`
			OnDemandCap        *struct {
				Val *float64 `json:"val"`
			} `json:"onDemandCap"`
			OnDemandUsed *struct {
				Val *float64 `json:"val"`
			} `json:"onDemandUsed"`
			SubscriptionTier string          `json:"subscriptionTier"`
			PrepaidBalance   json.RawMessage `json:"prepaidBalance"`
		} `json:"config"`
	}
	if err := c.GetJSON(ctx, billingURL, nil, &resp); err != nil {
		return err
	}
	cfg := resp.Config
	if cfg == nil {
		return fmt.Errorf("grok: billing response missing config")
	}
	plan := planName(cfg.SubscriptionTier)
	if plan == "" {
		plan = planName(resp.SubscriptionTier)
	}

	var start, end *time.Time
	if cfg.CurrentPeriod != nil {
		end = apikit.ParseTimePtr(cfg.CurrentPeriod.End)
		start = apikit.ParseTimePtr(cfg.CurrentPeriod.Start)
	}
	if end == nil {
		end = apikit.ParseTimePtr(cfg.BillingPeriodEnd)
		start = apikit.ParseTimePtr(cfg.BillingPeriodStart)
	}
	var pct *float64
	if cfg.CreditUsagePercent != nil {
		pct = cfg.CreditUsagePercent
	} else if cfg.OnDemandCap != nil && cfg.OnDemandCap.Val != nil && *cfg.OnDemandCap.Val > 0 && cfg.OnDemandUsed != nil && cfg.OnDemandUsed.Val != nil {
		pct = core.F64(*cfg.OnDemandUsed.Val / *cfg.OnDemandCap.Val * 100)
	}
	prepaid, hasPrepaid := prepaidUSD(cfg.PrepaidBalance)
	if pct == nil && end == nil && !hasPrepaid {
		return fmt.Errorf("grok: billing response had no usage data")
	}
	if pct != nil {
		window, label := "weekly", "Weekly credits"
		if start != nil && end != nil && end.After(*start) {
			minutes := int(end.Sub(*start).Minutes())
			if minutes > 8*24*60 {
				window, label = "monthly", "Monthly credits"
			}
		}
		r.Percent(window, label, *pct, end)
	}
	if hasPrepaid {
		r.Balance("credits", "Prepaid credits", prepaid, "usd")
	}

	// Plan tier lives in CLI settings (optional enrichment).
	var settings struct {
		Tier string `json:"subscription_tier_display"`
	}
	if err := c.GetJSON(ctx, settingsURL, nil, &settings); err == nil {
		if p := planName(settings.Tier); p != "" {
			plan = p
		}
	}
	if plan != "" {
		r.SetPlan(plan, planPrice[plan])
	} else {
		r.SetPlan("SuperGrok", 0)
	}
	return nil
}

// prepaidUSD parses {"val": cents} (an empty object means zero).
func prepaidUSD(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return 0, false
	}
	v, ok := m["val"]
	if !ok {
		if len(m) == 0 {
			return 0, true
		}
		return 0, false
	}
	cents, ok := apikit.Num(v)
	if !ok || cents < 0 {
		return 0, false
	}
	return cents / 100, true
}
