package codex

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// authFile is ~/.codex/auth.json (or $CODEX_HOME/auth.json). Read-only: Tally never refreshes
// or rewrites Codex credentials (the Codex CLI owns that file).
type authFile struct {
	AuthMode     string  `json:"auth_mode"`
	OpenAIAPIKey *string `json:"OPENAI_API_KEY"`
	Tokens       *struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

type authInfo struct {
	Email       string
	AccountID   string // ChatGPT account/workspace id
	PlanType    string // raw chatgpt_plan_type
	APIKeyMode  bool
	AccessToken string // only when not expired
	AccessExp   time.Time
}

func readAuth(home string, now time.Time) (*authInfo, error) {
	b, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil {
		return nil, err
	}
	var af authFile
	if err := json.Unmarshal(b, &af); err != nil {
		return nil, err
	}
	ai := &authInfo{}
	mode := strings.ToLower(strings.TrimSpace(af.AuthMode))
	hasKey := af.OpenAIAPIKey != nil && strings.TrimSpace(*af.OpenAIAPIKey) != ""
	if mode == "apikey" || mode == "api_key" || (mode == "" && hasKey && af.Tokens == nil) {
		ai.APIKeyMode = true
		return ai, nil
	}
	if af.Tokens == nil {
		return ai, nil
	}
	ai.AccountID = strings.TrimSpace(af.Tokens.AccountID)
	if claims := jwtClaims(af.Tokens.IDToken); claims != nil {
		ai.Email = str(claims["email"])
		auth, _ := claims["https://api.openai.com/auth"].(map[string]any)
		if prof, ok := claims["https://api.openai.com/profile"].(map[string]any); ok && ai.Email == "" {
			ai.Email = str(prof["email"])
		}
		ai.PlanType = str(auth["chatgpt_plan_type"])
		if ai.PlanType == "" {
			ai.PlanType = str(claims["chatgpt_plan_type"])
		}
		if ai.AccountID == "" {
			ai.AccountID = str(auth["chatgpt_account_id"])
		}
	}
	if at := strings.TrimSpace(af.Tokens.AccessToken); at != "" {
		exp := time.Time{}
		if c := jwtClaims(at); c != nil {
			if f, ok := c["exp"].(float64); ok {
				exp = time.Unix(int64(f), 0)
			}
			if ai.Email == "" {
				if prof, ok := c["https://api.openai.com/profile"].(map[string]any); ok {
					ai.Email = str(prof["email"])
				}
			}
		}
		ai.AccessExp = exp
		// Never refresh: only use a token that is still valid for a while.
		if exp.IsZero() || exp.After(now.Add(2*time.Minute)) {
			ai.AccessToken = at
		}
	}
	return ai, nil
}

func (a *authInfo) rawAccountID() string {
	if a.AccountID != "" {
		return a.AccountID
	}
	return a.Email
}

// planInfo maps chatgpt_plan_type to a display name, billing mode and monthly price.
func planInfo(plan string) (name, billing string, price *float64) {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "":
		return "", core.BillingUnknown, nil
	case "free", "guest":
		return "Free", core.BillingFree, core.F64(0)
	case "go":
		return "Go", core.BillingSubscription, nil
	case "plus":
		return "Plus", core.BillingSubscription, core.F64(20)
	case "pro":
		return "Pro", core.BillingSubscription, core.F64(200)
	case "team":
		return "Team", core.BillingSubscription, nil
	case "business":
		return "Business", core.BillingSubscription, nil
	case "enterprise":
		return "Enterprise", core.BillingSubscription, nil
	case "edu", "education", "k12":
		return "Edu", core.BillingSubscription, nil
	case "free_workspace":
		return "Free workspace", core.BillingFree, core.F64(0)
	default:
		p := strings.ReplaceAll(plan, "_", " ")
		return strings.ToUpper(p[:1]) + p[1:], core.BillingSubscription, nil
	}
}

func (a *authInfo) account(fallbackPlan string) core.Account {
	if a.APIKeyMode {
		return core.Account{Provider: providerID, AccountKey: "", Label: "Codex (API key)", BillingMode: core.BillingAPI}
	}
	plan := a.PlanType
	if plan == "" {
		plan = fallbackPlan
	}
	name, billing, price := planInfo(plan)
	return core.Account{
		Provider:       providerID,
		AccountKey:     core.AccountKey(a.rawAccountID()),
		Label:          a.Email,
		PlanName:       name,
		BillingMode:    billing,
		PlanMonthlyUSD: price,
	}
}

func jwtClaims(tok string) map[string]any {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) < 2 {
		return nil
	}
	seg := parts[1]
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
