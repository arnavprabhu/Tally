package copilot

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

func looksLikeGitHubToken(s string) bool {
	for _, p := range []string{"gho_", "ghu_", "ghp_", "github_pat_"} {
		if strings.HasPrefix(s, p) && len(s) > len(p)+10 && !strings.ContainsAny(s, " \t\n") {
			return true
		}
	}
	return false
}

// resolveToken returns a GitHub OAuth token and whether it was explicitly configured.
// Never refreshes or writes anything.
func resolveToken(ctx context.Context, env *core.Env) (string, bool) {
	if k := strings.TrimSpace(env.APIKey()); k != "" {
		return k, true
	}
	// Copilot editor plugins (VS Code / JetBrains / Neovim): {"github.com:<app>": {"oauth_token": "…"}}.
	for _, name := range []string{"apps.json", "hosts.json"} {
		var m map[string]map[string]any
		if kit.ReadJSON(filepath.Join(pluginDir(env), name), &m) != nil {
			continue
		}
		for host, v := range m {
			if strings.HasPrefix(host, "github.com") {
				if t := kit.Str(v["oauth_token"]); t != "" {
					return t, false
				}
			}
		}
	}
	// Copilot CLI plaintext fallback store (only when the OS keychain was unavailable).
	var cfg any
	if kit.ReadJSON(filepath.Join(copilotDir(env), "config.json"), &cfg) == nil {
		if t := findToken(cfg, "", 0); t != "" {
			return t, false
		}
	}
	// gh with insecure (file) storage.
	if t := ghHostsToken(filepath.Join(kit.ConfigHome(env.Home), "gh", "hosts.yml")); t != "" {
		return t, false
	}
	// gh keyring storage: only in an interactive `tally sync`, never from the daemon.
	if env.Interactive {
		if gh := kit.LookPath("gh", "/opt/homebrew/bin", "/usr/local/bin"); gh != "" {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			out, err := exec.CommandContext(cctx, gh, "auth", "token", "--hostname", "github.com").Output()
			if t := strings.TrimSpace(string(out)); err == nil && looksLikeGitHubToken(t) {
				return t, false
			}
		}
	}
	return "", false
}

// findToken walks a JSON value for a GitHub token stored under a key mentioning "token".
func findToken(v any, key string, depth int) string {
	if depth > 6 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if strings.Contains(strings.ToLower(key), "token") && looksLikeGitHubToken(x) {
			return x
		}
	case map[string]any:
		for k, vv := range x {
			nk := k
			if !strings.Contains(strings.ToLower(k), "token") {
				nk = key + "." + k
			}
			if t := findToken(vv, nk, depth+1); t != "" {
				return t
			}
		}
	case []any:
		for _, vv := range x {
			if t := findToken(vv, key, depth+1); t != "" {
				return t
			}
		}
	}
	return ""
}

// ghHostsToken reads `oauth_token:` under the github.com block of gh's hosts.yml.
func ghHostsToken(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	inGitHub := false
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			inGitHub = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ":")) == "github.com"
			continue
		}
		if !inGitHub {
			continue
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "oauth_token:") {
			v := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "oauth_token:")), `"'`)
			if v != "" {
				return v
			}
		}
	}
	return ""
}

func headers(token string) map[string]string {
	return map[string]string{
		"Authorization":         "token " + token,
		"Editor-Version":        "vscode/1.96.2",
		"Editor-Plugin-Version": "copilot-chat/0.26.7",
		"User-Agent":            "GitHubCopilotChat/0.26.7",
		"X-Github-Api-Version":  "2025-04-01",
	}
}

type snapshot struct {
	Entitlement      *float64 `json:"entitlement"`
	Remaining        *float64 `json:"remaining"`
	PercentRemaining *float64 `json:"percent_remaining"`
	Unlimited        bool     `json:"unlimited"`
	CreditsUsed      *float64 `json:"credits_used"`
}

type usageResponse struct {
	CopilotPlan       string               `json:"copilot_plan"`
	TokenBasedBilling bool                 `json:"token_based_billing"`
	QuotaResetDate    string               `json:"quota_reset_date"`
	QuotaSnapshots    map[string]*snapshot `json:"quota_snapshots"`
	MonthlyQuotas     map[string]float64   `json:"monthly_quotas"`
	LimitedUserQuotas map[string]float64   `json:"limited_user_quotas"`
}

func fetchQuota(ctx context.Context, env *core.Env, base, token string) (core.Account, []core.Limit, error) {
	var u usageResponse
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/copilot_internal/user", headers(token), nil, &u); err != nil {
		return core.Account{}, nil, err
	}
	acct := core.Account{Provider: id}
	var who struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if kit.FetchJSON(ctx, env.HTTP, "GET", base+"/user", map[string]string{"Authorization": "token " + token}, nil, &who) == nil && who.Login != "" {
		acct.AccountKey = core.AccountKey("github:" + strconv.FormatInt(who.ID, 10))
		acct.Label = who.Login
	}
	applyPlan(&acct, u.CopilotPlan)
	return acct, limitsFrom(u, acct.AccountKey), nil
}

func applyPlan(a *core.Account, plan string) {
	p := strings.ToLower(strings.TrimSpace(plan))
	if p == "" || p == "unknown" {
		a.BillingMode = core.BillingUnknown
		return
	}
	a.PlanName = "Copilot " + strings.ToUpper(p[:1]) + strings.ReplaceAll(p[1:], "_", " ")
	a.BillingMode = core.BillingSubscription
	switch p {
	case "free":
		a.BillingMode = core.BillingFree
	case "individual", "pro":
		a.PlanMonthlyUSD = core.F64(10)
	case "individual_pro", "pro_plus", "pro+":
		a.PlanMonthlyUSD = core.F64(39)
	case "business":
		a.PlanMonthlyUSD = core.F64(19)
	case "enterprise":
		a.PlanMonthlyUSD = core.F64(39)
	}
}

func usable(s *snapshot) bool {
	if s == nil || s.Unlimited {
		return false
	}
	if s.Entitlement != nil && s.Remaining != nil && *s.Entitlement == 0 && *s.Remaining == 0 {
		return false // placeholder (token-based billing seats)
	}
	return s.PercentRemaining != nil || (s.Entitlement != nil && *s.Entitlement > 0 && s.Remaining != nil)
}

func limitsFrom(u usageResponse, account string) []core.Limit {
	var resets *time.Time
	if t, ok := kit.ParseTime(u.QuotaResetDate); ok {
		resets = &t
	}
	snaps := map[string]*snapshot{}
	for k, v := range u.QuotaSnapshots {
		snaps[k] = v
	}
	// Free plans: monthly_quotas (limits) + limited_user_quotas (remaining).
	for _, k := range []struct{ snap, src string }{{"premium_interactions", "completions"}, {"chat", "chat"}} {
		if usable(snaps[k.snap]) {
			continue
		}
		total, tok := u.MonthlyQuotas[k.src]
		rem, rok := u.LimitedUserQuotas[k.src]
		if tok && rok && total > 0 {
			r := rem
			if r < 0 {
				r = 0
			}
			pct := r / total * 100
			snaps[k.snap] = &snapshot{Entitlement: &total, Remaining: &r, PercentRemaining: &pct}
		}
	}
	var out []core.Limit
	for _, w := range []struct{ key, window, label string }{
		{"premium_interactions", "premium", "Premium requests (monthly)"},
		{"chat", "chat", "Chat (monthly)"},
	} {
		s := snaps[w.key]
		if !usable(s) {
			continue
		}
		var pct float64
		if s.PercentRemaining != nil {
			pct = 100 - *s.PercentRemaining
		} else {
			pct = 100 - *s.Remaining / *s.Entitlement * 100
		}
		l := kit.PercentLimit(id, account, w.window, w.label, pct, resets)
		if s.Entitlement != nil && s.Remaining != nil && *s.Entitlement > 0 {
			used := *s.Entitlement - *s.Remaining
			if used < 0 {
				used = 0
			}
			l.Used, l.Limit, l.Unit = core.F64(used), core.F64(*s.Entitlement), "requests"
		}
		out = append(out, l)
	}
	return out
}
