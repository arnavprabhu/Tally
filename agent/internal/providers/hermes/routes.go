package hermes

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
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
}

func (r *routeInfo) account() core.Account {
	billing := r.billing
	switch {
	case billing == core.BillingFree:
	case r.sawIncluded:
		billing = core.BillingSubscription
	case r.id == "anthropic" && r.oauth && !r.apiKey:
		billing = core.BillingSubscription // Claude Pro/Max login borrowed by Hermes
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
		Label:       "Hermes Agent · " + r.name,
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

type authKind struct{ oauth, apiKey bool }

// homeAuth: provider id → which credential kinds this home holds (values never retained).
type homeAuth map[string]authKind

func readHomeAuth(home string) homeAuth {
	out := homeAuth{}
	data, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil || len(data) > 8<<20 {
		return out
	}
	var root struct {
		Providers map[string]json.RawMessage `json:"providers"`
		Pool      map[string][]struct {
			AuthType string `json:"auth_type"`
		} `json:"credential_pool"`
	}
	if json.Unmarshal(data, &root) != nil {
		return out
	}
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
			} else {
				k.apiKey = true
			}
		}
		out[providerID(p)] = k
	}
	return out
}
