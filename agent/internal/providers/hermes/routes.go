package hermes

import (
	"bytes"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

// routeInfo is one Hermes billing route → one Tally account under provider "hermes".
// The account key depends only on the row's recorded provider/base URL (never on mutable
// login state), so a row's hour buckets never move between accounts; the account's billing
// mode reflects the current Hermes logins and the recorded billing mode.
type routeInfo struct {
	id, name      string
	billing       string // default billing mode for the route
	sawIncluded   bool   // Hermes recorded billing_mode=subscription_included for this route
	oauth, apiKey bool   // current Hermes credentials for the route's provider
	oauthFirst    bool   // an OAuth token Hermes resolves before any API key (ANTHROPIC_TOKEN)
}

func (r *routeInfo) key() string { return core.AccountKey("hermes:" + r.id) }

func (r *routeInfo) observe(rw row, auth homeAuth) {
	if rw.mode == "subscription_included" || (r.id == "cline" && strings.HasPrefix(strings.ToLower(rw.model), "cline-pass/")) {
		r.sawIncluded = true
	}
	p, _ := rw.route()
	a := auth[providerID(p)]
	r.oauth = r.oauth || a.oauth
	r.apiKey = r.apiKey || a.apiKey
	r.oauthFirst = r.oauthFirst || a.oauthFirst
}

func (r *routeInfo) account() core.Account {
	billing := r.billing
	switch {
	case billing == core.BillingFree:
	case r.sawIncluded:
		billing = core.BillingSubscription
	case r.id == "anthropic" && r.oauth && (!r.apiKey || r.oauthFirst):
		billing = core.BillingSubscription // Claude Pro/Max login borrowed by Hermes
	}
	name := r.name
	if r.id == "anthropic" && billing == core.BillingSubscription {
		name = "Claude (Pro/Max login)"
	}
	plan := "via Hermes Agent"
	switch billing {
	case core.BillingSubscription:
		plan = "included in subscription (via Hermes Agent)"
	case core.BillingFree:
		plan = "local inference (via Hermes Agent)"
	case core.BillingAPI:
		plan = "pay-per-token (via Hermes Agent)"
	}
	return core.Account{
		Provider:    id,
		AccountKey:  r.key(),
		Label:       "Hermes Agent · " + name,
		PlanName:    plan,
		BillingMode: billing,
	}
}

func providerID(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if i := strings.IndexByte(p, ':'); i > 0 { // custom:<name> pools
		p = p[:i]
	}
	if c, ok := providerAliases[p]; ok {
		return c
	}
	return p
}

// providerAliases folds Hermes' provider aliases (hermes_cli/providers.py, auth.py) into the
// canonical id, so one login never splits into several route accounts.
var providerAliases = map[string]string{
	"chatgpt": "openai-codex", "chatgpt-codex": "openai-codex",
	"copilot-acp": "copilot", "github-copilot": "copilot", "github-copilot-acp": "copilot",
	"gemini-cli": "google-gemini-cli",
}

// subscription-login routes Hermes can drive (inference billed to a plan, not per token).
var subscriptionRoutes = map[string]string{
	"openai-codex":      "ChatGPT (Codex)",
	"copilot":           "GitHub Copilot",
	"xai-oauth":         "Grok (xAI login)",
	"qwen-oauth":        "Qwen (OAuth)",
	"minimax-oauth":     "MiniMax (OAuth)",
	"google-gemini-cli": "Gemini (Google login)",
}

// hostRoutes names custom endpoints that point at a known vendor.
var hostRoutes = map[string]string{
	"api.cline.bot": "cline", "api.anthropic.com": "anthropic", "api.openai.com": "openai",
	"openrouter.ai": "openrouter", "api.deepseek.com": "deepseek", "api.x.ai": "xai",
	"api.z.ai": "zai", "api.moonshot.ai": "moonshot", "api.groq.com": "groq",
	"api.fireworks.ai": "fireworks", "api.together.xyz": "together", "api.mistral.ai": "mistral",
	"generativelanguage.googleapis.com": "gemini", "api.githubcopilot.com": "copilot",
}

var localProviders = map[string]bool{
	"lmstudio": true, "ollama": true, "local": true, "llamacpp": true, "llama.cpp": true,
	"vllm": true, "mlx": true, "omlx": true, "sglang": true,
}

var apiNames = map[string]string{
	"anthropic": "Anthropic API", "openrouter": "OpenRouter", "openai": "OpenAI API",
	"gemini": "Gemini API", "google": "Gemini API", "deepseek": "DeepSeek", "xai": "xAI API",
	"groq": "Groq", "fireworks": "Fireworks", "together": "Together", "mistral": "Mistral",
	"zai": "Z.ai", "kimi": "Kimi", "moonshot": "Moonshot", "minimax": "MiniMax",
	"bedrock": "Amazon Bedrock", "vertex": "Vertex AI", "azure": "Azure OpenAI",
	"custom": "Custom endpoint", "unknown": "Unknown route",
}

// classify maps a recorded (billing provider, base URL) to its route.
func classify(provider, baseURL string) routeInfo {
	p := providerID(provider)
	switch {
	case claudeSubscriptionRoute(p, baseURL):
		// A Hermes plugin that drives the user's Claude Pro/Max login through the official Claude
		// Code CLI (claude-subscription-directsdk[-experimental]). Usage draws on the Claude plan,
		// whose price and limit windows are reported by the `claude` provider. The id stays the
		// recorded provider id so existing hour buckets keep their account.
		if p == "" || p == "custom" {
			p = hostOf(baseURL)
		}
		return routeInfo{id: p, name: "Claude subscription (DirectSDK)", billing: core.BillingSubscription}
	case p == "nous" || hostMatches(baseURL, "nousresearch.com"):
		// Nous Portal inference draws on the Nous account's subscription/top-up credits; the
		// money side (plan price, credits) is reported by the `nous` provider.
		return routeInfo{id: "nous", name: "Nous Portal", billing: core.BillingSubscription}
	case hostMatches(baseURL, "chatgpt.com"):
		// The ChatGPT backend only accepts a ChatGPT login, so whatever provider name the row
		// carries (openai, custom:<name>, ...) this is the ChatGPT subscription, not the API.
		p = "openai-codex"
	case localProviders[p] || isLocalURL(baseURL):
		return routeInfo{id: "local", name: "Local models", billing: core.BillingFree}
	}
	if p == "" || p == "custom" || p == "unknown" {
		if hr, ok := hostRoutes[hostOf(baseURL)]; ok {
			p = hr // a custom endpoint pointed at a known vendor
		}
	}
	if p == "cline" {
		// Cline's API serves both ClinePass (subscription) and pay-as-you-go credits;
		// observe() upgrades the account when ClinePass models were used.
		return routeInfo{id: p, name: "Cline", billing: core.BillingAPI}
	}
	if n, ok := subscriptionRoutes[p]; ok {
		return routeInfo{id: p, name: n, billing: core.BillingSubscription}
	}
	if p == "" {
		p = "unknown"
	}
	n := apiNames[p]
	if n == "" {
		n = p
	}
	return routeInfo{id: p, name: n, billing: core.BillingAPI}
}

// claudeSubscriptionRoute reports whether a recorded route is Hermes' Claude-subscription
// plugin, recorded as provider "claude-subscription-directsdk-experimental" with base URL
// "process://claude-subscription-directsdk-experimental" (a local CLI process, not HTTP).
func claudeSubscriptionRoute(p, baseURL string) bool {
	return strings.HasPrefix(p, "claude-subscription") ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(baseURL)), "process://claude-subscription")
}

func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func hostMatches(raw, domain string) bool {
	h := hostOf(raw)
	return h != "" && (h == domain || strings.HasSuffix(h, "."+domain))
}

func isLocalURL(raw string) bool {
	h := hostOf(raw)
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || h == "host.docker.internal" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())
}

/* ───────── Hermes home metadata (read-only, no secrets kept) ───────── */

type authKind struct{ oauth, apiKey, oauthFirst bool }

// homeAuth: provider id → which credential kinds this home holds (values never retained).
type homeAuth map[string]authKind

// readHomeAuth classifies the credentials a Hermes home can use, per provider. userHome is the
// OS user's home (for the borrowed Claude Code login). Secret values are only classified by
// shape and never kept.
func readHomeAuth(home, userHome string) homeAuth {
	out := homeAuth{}
	dotEnv := filepath.Join(home, ".env")
	if data, err := os.ReadFile(filepath.Join(home, "auth.json")); err == nil && len(data) <= 8<<20 {
		var root struct {
			Providers map[string]json.RawMessage `json:"providers"`
			Pool      map[string][]struct {
				AuthType string `json:"auth_type"`
				Source   string `json:"source"`
			} `json:"credential_pool"`
		}
		if json.Unmarshal(data, &root) == nil {
			for p := range root.Providers { // providers.* holds OAuth/device-code logins
				k := out[providerID(p)]
				k.oauth = true
				out[providerID(p)] = k
			}
			for p, entries := range root.Pool {
				k := out[providerID(p)]
				for _, e := range entries {
					if strings.HasPrefix(strings.ToLower(e.AuthType), "oauth") {
						k.oauth = true
					} else if v, ok := strings.CutPrefix(e.Source, "env:"); ok && kit.ReadDotEnv(dotEnv, v) == "" {
						// A row Hermes seeded from an env var that is now empty: stale, unusable.
						continue
					} else {
						k.apiKey = true
					}
				}
				out[providerID(p)] = k
			}
		}
	}
	out["anthropic"] = anthropicAuth(home, userHome, out["anthropic"])
	return out
}

// anthropicAuth adds the Anthropic credentials Hermes resolves outside auth.json, in its
// resolve_anthropic_token order (agent/anthropic_credentials.py): ANTHROPIC_TOKEN /
// CLAUDE_CODE_OAUTH_TOKEN, then ANTHROPIC_API_KEY (both from the home's .env), Hermes' own
// PKCE login (.anthropic_oauth.json), and the borrowed Claude Code login unless
// auth.adopt_external_logins is false. With no key at all Hermes runs on the Claude login.
func anthropicAuth(home, userHome string, k authKind) authKind {
	dotEnv := filepath.Join(home, ".env")
	tok := kit.ReadDotEnv(dotEnv, "ANTHROPIC_TOKEN")
	if tok == "" {
		tok = kit.ReadDotEnv(dotEnv, "CLAUDE_CODE_OAUTH_TOKEN")
	}
	if tok != "" {
		if anthropicOAuthToken(tok) {
			k.oauth, k.oauthFirst = true, true
		} else {
			k.apiKey = true // a Console key pasted into ANTHROPIC_TOKEN
		}
	}
	if kit.ReadDotEnv(dotEnv, "ANTHROPIC_API_KEY") != "" {
		k.apiKey = true
	}
	if fileExists(filepath.Join(home, ".anthropic_oauth.json")) {
		k.oauth = true
	}
	if adoptsExternalLogins(home) && claudeCodeLogin(userHome) {
		k.oauth = true
	}
	return k
}

// anthropicOAuthToken mirrors Hermes' _is_oauth_token: setup/OAuth tokens, JWTs and cc- tokens.
func anthropicOAuthToken(v string) bool {
	return strings.HasPrefix(v, "sk-ant-oat") || strings.HasPrefix(v, "eyJ") || strings.HasPrefix(v, "cc-")
}

var adoptOff = regexp.MustCompile(`(?m)^\s+adopt_external_logins:\s*["']?(false|no|off)["']?\s*(#.*)?$`)

func adoptsExternalLogins(home string) bool {
	data, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	return err != nil || len(data) > 8<<20 || !adoptOff.Match(data)
}

// claudeCodeLogin reports whether Claude Code is signed in with a Claude account: its
// credentials file (Linux/Windows), or the account metadata in .claude.json (macOS keeps the
// token in the Keychain, which is never touched).
func claudeCodeLogin(userHome string) bool {
	dirs := []string{filepath.Join(userHome, ".claude")}
	for _, d := range strings.Split(os.Getenv("CLAUDE_CONFIG_DIR"), ",") {
		if d = strings.TrimSpace(d); d != "" {
			dirs = append(dirs, kit.ExpandHome(userHome, d))
		}
	}
	configs := []string{filepath.Join(userHome, ".claude.json")}
	for _, d := range dirs {
		if fileExists(filepath.Join(d, ".credentials.json")) {
			return true
		}
		configs = append(configs, filepath.Join(d, ".claude.json"))
	}
	for _, c := range configs {
		if st, err := os.Stat(c); err != nil || !st.Mode().IsRegular() || st.Size() > 64<<20 {
			continue
		}
		if data, err := os.ReadFile(c); err == nil && bytes.Contains(data, []byte(`"oauthAccount"`)) {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
