package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// claudeConfig is the subset of ~/.claude.json we read (never the whole file into memory
// beyond decoding; prompts/history in "projects" are not touched except the keys).
type claudeConfig struct {
	OAuthAccount *struct {
		AccountUUID               string `json:"accountUuid"`
		EmailAddress              string `json:"emailAddress"`
		OrganizationName          string `json:"organizationName"`
		OrganizationUUID          string `json:"organizationUuid"`
		OrganizationType          string `json:"organizationType"`
		OrganizationRateLimitTier string `json:"organizationRateLimitTier"`
		UserRateLimitTier         string `json:"userRateLimitTier"`
		BillingType               string `json:"billingType"`
		SeatTier                  string `json:"seatTier"`
	} `json:"oauthAccount"`
	PrimaryAPIKey        string                     `json:"primaryApiKey"` // presence only
	Projects             map[string]json.RawMessage `json:"projects"`
	LastReleaseNotesSeen string                     `json:"lastReleaseNotesSeen"`
}

// configPaths mirrors CodexBar ClaudeConfigPaths.accountConfigURL (profile .config.json first).
func configPaths(home string, opts map[string]string) []string {
	var out []string
	for _, d := range configDirs(home, opts) {
		out = append(out, filepath.Join(d, ".config.json"), filepath.Join(d, ".claude.json"))
	}
	out = append(out, filepath.Join(home, ".claude", ".config.json"), filepath.Join(home, ".claude.json"))
	return out
}

func readClaudeConfig(home string, opts map[string]string) (*claudeConfig, bool) {
	for _, p := range configPaths(home, opts) {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var c claudeConfig
		if json.Unmarshal(data, &c) != nil {
			continue
		}
		return &c, true
	}
	return nil, false
}

// knownProjectDirs maps Claude's encoded project dir name → basename of the real path,
// built from the "projects" keys in ~/.claude.json (full paths; only basenames are kept).
func knownProjectDirs(c *claudeConfig) map[string]string {
	m := map[string]string{}
	if c == nil {
		return m
	}
	for p := range c.Projects {
		if name := core.ProjectName(p); name != "" {
			m[encodeProjectPath(p)] = name
		}
	}
	return m
}

type planInfo struct {
	Name  string
	Price *float64
}

// inferPlan follows CodexBar ClaudePlan: subscriptionType (credentials) / organizationType
// first, then the rate-limit tier; Max gets its usage multiplier ("Max 5x"/"Max 20x").
func inferPlan(subscriptionType, orgType string, tiers ...string) (planInfo, bool) {
	family := ""
	for _, s := range []string{subscriptionType, orgType} {
		if f := planFamily(s); f != "" {
			family = f
			break
		}
	}
	tier := ""
	for _, t := range tiers {
		if strings.TrimSpace(t) != "" {
			tier = strings.ToLower(t)
			break
		}
	}
	if family == "" {
		family = planFamily(tier)
	}
	switch family {
	case "pro":
		return planInfo{"Pro", core.F64(20)}, true
	case "max":
		switch maxMultiplier(tier) {
		case "5x":
			return planInfo{"Max 5x", core.F64(100)}, true
		case "20x":
			return planInfo{"Max 20x", core.F64(200)}, true
		case "":
			return planInfo{"Max", nil}, true
		default:
			return planInfo{"Max " + maxMultiplier(tier), nil}, true
		}
	case "team":
		return planInfo{"Team", nil}, true
	case "enterprise":
		return planInfo{"Enterprise", nil}, true
	}
	return planInfo{}, false
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func planFamily(s string) string {
	for _, w := range words(s) {
		switch w {
		case "max", "pro", "team", "enterprise":
			return w
		}
	}
	return ""
}

func maxMultiplier(tier string) string {
	ws := words(tier)
	for i, w := range ws {
		if w == "max" && i+1 < len(ws) {
			m := ws[i+1]
			if len(m) > 1 && m[len(m)-1] == 'x' && strings.Trim(m[:len(m)-1], "0123456789") == "" {
				return m
			}
		}
	}
	return ""
}

// buildAccount derives the provider account from Claude's config + (optional) credentials.
func buildAccount(c *claudeConfig, creds *oauthCreds) (core.Account, bool) {
	acct := core.Account{Provider: providerID, BillingMode: core.BillingUnknown}
	subType, credTier := "", ""
	if creds != nil {
		subType, credTier = creds.SubscriptionType, creds.RateLimitTier
	}
	if c != nil && c.OAuthAccount != nil {
		oa := c.OAuthAccount
		raw := strings.TrimSpace(oa.EmailAddress)
		if raw == "" {
			raw = oa.AccountUUID
		}
		acct.AccountKey = core.AccountKey(raw)
		acct.Label = strings.TrimSpace(oa.EmailAddress)
		if acct.Label == "" {
			acct.Label = strings.TrimSpace(oa.OrganizationName)
		}
		if p, ok := inferPlan(subType, oa.OrganizationType, credTier, oa.OrganizationRateLimitTier, oa.UserRateLimitTier); ok {
			acct.PlanName = p.Name
			acct.PlanMonthlyUSD = p.Price
			acct.BillingMode = core.BillingSubscription
		} else {
			bt := strings.ToLower(oa.BillingType + " " + oa.OrganizationType)
			if strings.Contains(bt, "api") || strings.Contains(bt, "console") || strings.Contains(bt, "prepaid") {
				acct.BillingMode = core.BillingAPI
			}
		}
		return acct, acct.AccountKey != ""
	}
	if p, ok := inferPlan(subType, "", credTier); ok && creds != nil {
		acct.PlanName = p.Name
		acct.PlanMonthlyUSD = p.Price
		acct.BillingMode = core.BillingSubscription
		return acct, true
	}
	// No OAuth login: Claude Code is driven by an API key (pay per token).
	if (c != nil && c.PrimaryAPIKey != "") || getenv("ANTHROPIC_API_KEY") != "" {
		acct.BillingMode = core.BillingAPI
		acct.Label = "Anthropic API key"
		return acct, true
	}
	return acct, false
}
