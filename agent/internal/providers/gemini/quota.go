package gemini

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const (
	codeAssistURL = "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist"
	quotaURL      = "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota"
)

type endpoints struct{ codeAssist, quota string }

type oauthCreds struct {
	AccessToken string  `json:"access_token"`
	IDToken     string  `json:"id_token"`
	ExpiryDate  float64 `json:"expiry_date"` // ms
}

// authType reads ~/.gemini/settings.json security.auth.selectedType (or legacy selectedAuthType).
func authType(dir string) string {
	var s map[string]any
	if kit.ReadJSON(filepath.Join(dir, "settings.json"), &s) != nil {
		return ""
	}
	if t := kit.Str(kit.Get(s, "security", "auth", "selectedType")); t != "" {
		return t
	}
	return kit.Str(s["selectedAuthType"])
}

func fetchQuota(ctx context.Context, env *core.Env, dir string, ep endpoints) (*core.Account, []core.Limit, error) {
	switch authType(dir) {
	case "gemini-api-key", "vertex-ai", "cloud-shell":
		return nil, nil, nil // quota API only applies to Google-login (OAuth) auth
	}
	var creds oauthCreds
	if err := kit.ReadJSON(filepath.Join(dir, "oauth_creds.json"), &creds); err != nil || creds.AccessToken == "" {
		return nil, nil, nil
	}
	claims := kit.JWTClaims(creds.IDToken)
	email := kit.Str(claims["email"])
	hd := kit.Str(claims["hd"])
	acct := &core.Account{Provider: id, AccountKey: core.AccountKey(email), Label: email, BillingMode: core.BillingUnknown}
	if creds.ExpiryDate > 0 && creds.ExpiryDate/1000 < float64(env.Now.Unix()) {
		// Read-only policy: never refresh Google tokens; the Gemini CLI refreshes on next use.
		kit.Logf(env, "gemini: OAuth access token expired; run `gemini` once to refresh — skipping quota")
		return nil, nil, nil // don't publish a plan-less account snapshot
	}
	auth := map[string]string{"Authorization": "Bearer " + creds.AccessToken}

	var ca map[string]any
	caErr := kit.FetchJSON(ctx, env.HTTP, "POST", ep.codeAssist, auth,
		map[string]any{"metadata": map[string]any{"ideType": "GEMINI_CLI", "pluginType": "GEMINI"}}, &ca)
	projectID := ""
	if caErr == nil {
		projectID, acct.PlanName = parseCodeAssist(ca, hd)
		acct.BillingMode = billingFor(acct.PlanName)
	} else if kit.IsAuthError(caErr) {
		return acct, nil, errors.New("gemini: Google login rejected — run `gemini` to sign in again")
	}

	body := map[string]any{}
	if projectID != "" {
		body["project"] = projectID
	}
	var q quotaResponse
	if err := kit.FetchJSON(ctx, env.HTTP, "POST", ep.quota, auth, body, &q); err != nil {
		if kit.IsAuthError(err) {
			return acct, nil, errors.New("gemini: quota request unauthorized (" + err.Error() + ")")
		}
		return acct, nil, errors.New("gemini: quota: " + err.Error())
	}
	return acct, quotaLimits(q, acct.AccountKey), nil
}

func parseCodeAssist(ca map[string]any, hostedDomain string) (projectID, plan string) {
	switch p := ca["cloudaicompanionProject"].(type) {
	case string:
		projectID = strings.TrimSpace(p)
	case map[string]any:
		projectID = kit.FirstStr(p, "id", "projectId")
	}
	if name := kit.Str(kit.Get(ca, "paidTier", "name")); name != "" {
		return projectID, name
	}
	switch kit.Str(kit.Get(ca, "currentTier", "id")) {
	case "standard-tier":
		plan = "Paid"
	case "free-tier":
		if hostedDomain != "" {
			plan = "Workspace"
		} else {
			plan = "Free"
		}
	case "legacy-tier":
		plan = "Legacy"
	}
	return projectID, plan
}

func billingFor(plan string) string {
	switch plan {
	case "":
		return core.BillingUnknown
	case "Free":
		return core.BillingFree
	}
	return core.BillingSubscription
}

type quotaResponse struct {
	Buckets []struct {
		RemainingFraction *float64 `json:"remainingFraction"`
		ResetTime         string   `json:"resetTime"`
		ModelID           string   `json:"modelId"`
		TokenType         string   `json:"tokenType"`
	} `json:"buckets"`
}

// quotaLimits: lowest remaining fraction per model, then grouped into Pro / Flash /
// Flash Lite tiers (lowest wins), like CodexBar's GeminiStatusSnapshot.
func quotaLimits(q quotaResponse, account string) []core.Limit {
	type mq struct {
		frac  float64
		reset *time.Time
	}
	perModel := map[string]mq{}
	for _, b := range q.Buckets {
		if b.ModelID == "" || b.RemainingFraction == nil {
			continue
		}
		var reset *time.Time
		if t, ok := kit.ParseTime(b.ResetTime); ok {
			reset = &t
		}
		if cur, ok := perModel[b.ModelID]; !ok || *b.RemainingFraction < cur.frac {
			perModel[b.ModelID] = mq{*b.RemainingFraction, reset}
		}
	}
	tiers := []struct {
		window, label string
		match         func(string) bool
	}{
		{"daily_pro", "Pro models (daily)", func(m string) bool { return strings.Contains(m, "pro") }},
		{"daily_flash", "Flash models (daily)", func(m string) bool { return strings.Contains(m, "flash") && !strings.Contains(m, "flash-lite") }},
		{"daily_flash_lite", "Flash Lite models (daily)", func(m string) bool { return strings.Contains(m, "flash-lite") }},
	}
	models := make([]string, 0, len(perModel))
	for m := range perModel {
		models = append(models, m)
	}
	sort.Strings(models)
	var out []core.Limit
	for _, t := range tiers {
		var best *mq
		for _, m := range models {
			if !t.match(strings.ToLower(m)) {
				continue
			}
			v := perModel[m]
			if best == nil || v.frac < best.frac {
				vv := v
				best = &vv
			}
		}
		if best != nil {
			out = append(out, kit.PercentLimit(id, account, t.window, t.label, 100-best.frac*100, best.reset))
		}
	}
	return out
}
