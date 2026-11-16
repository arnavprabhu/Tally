package uraioncode

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

// UraionCode's own provider ids (uraion-core: passthrough, provider::chatgpt,
// provider::claude, local).
const (
	passthroughProvider = "claude-code"
	chatgptProvider     = "chatgpt"
	claudeProvider      = "claude"
	localProvider       = "uraion-local"

	passthroughRoute = "claude-code"
	localRoute       = "local"
)

// route is one billing route → one Tally account under provider "uraioncode". The account
// key depends only on the recorded provider id, so a step's hour bucket never moves
// between accounts.
type route struct {
	id, name   string
	billing    string
	pricing    string // provider id Tally's pricing table knows
	sawMetered bool
}

func (r *route) key() string { return core.AccountKey("uraioncode:" + r.id) }

func (r *route) account() core.Account {
	billing, plan := r.billing, ""
	switch {
	case billing == core.BillingSubscription:
		plan = "included in subscription (via UraionCode)"
	case billing == core.BillingFree:
		plan = "local inference (via UraionCode)"
	case r.sawMetered:
		billing, plan = core.BillingAPI, "pay-per-token (via UraionCode)"
	default:
		plan = "via UraionCode"
	}
	return core.Account{
		Provider:    id,
		AccountKey:  r.key(),
		Label:       "UraionCode · " + r.name,
		PlanName:    plan,
		BillingMode: billing,
	}
}

// classify maps a step's provider id and billing kind to its route. Subscription routes
// carry no plan price: the plan itself is already Tally's codex/claude account, and pricing
// it here as well would count it twice in real spend.
func classify(provider, kind string, local map[string]bool) route {
	p := strings.ToLower(strings.TrimSpace(provider))
	switch {
	case p == passthroughProvider || kind == "reported":
		return route{id: passthroughRoute, name: "Claude Code", billing: core.BillingSubscription, pricing: "anthropic"}
	case p == chatgptProvider:
		return route{id: chatgptProvider, name: "ChatGPT subscription", billing: core.BillingSubscription, pricing: "openai"}
	case p == claudeProvider:
		return route{id: claudeProvider, name: "Claude subscription", billing: core.BillingSubscription, pricing: "anthropic"}
	case p == localProvider || kind == "local" || local[p] || localIDs[p]:
		return route{id: localRoute, name: "Local models", billing: core.BillingFree}
	case p == "":
		return route{id: "unknown", name: "Unknown provider", billing: core.BillingUnknown, pricing: id}
	}
	name := apiNames[p]
	if name == "" {
		name = p
	}
	return route{id: p, name: name, billing: core.BillingUnknown, pricing: kit.PricingProvider(p, p)}
}

// localIDs are models.dev / UraionCode provider ids that always run on this machine.
var localIDs = map[string]bool{
	"omlx": true, "ollama": true, "lmstudio": true, "llamacpp": true, "llama.cpp": true,
	"vllm": true, "mlx": true, "sglang": true, "local": true,
}

var apiNames = map[string]string{
	"openrouter": "OpenRouter", "anthropic": "Anthropic API", "openai": "OpenAI API",
	"google": "Gemini API", "google-vertex": "Vertex AI", "amazon-bedrock": "AWS Bedrock",
	"azure": "Azure OpenAI", "deepseek": "DeepSeek", "xai": "xAI API", "groq": "Groq",
	"mistral": "Mistral", "fireworks-ai": "Fireworks", "togetherai": "Together",
	"moonshotai": "Moonshot", "zai": "Z.ai", "minimax": "MiniMax", "cerebras": "Cerebras",
	"github-copilot": "GitHub Copilot", "opencode": "OpenCode Zen", "vercel": "Vercel AI Gateway",
}

// configDirs are UraionCode's global config directories (uraion-core paths.rs).
func configDirs(home string) []string {
	var c []string
	if v := strings.TrimSpace(os.Getenv("URAIONCODE_CONFIG_DIR")); v != "" {
		c = append(c, kit.ExpandHome(home, v))
	}
	if v := strings.TrimSpace(os.Getenv("URAIONCODE_DATA_DIR")); v != "" {
		c = append(c, filepath.Join(kit.ExpandHome(home, v), "config"))
	}
	return append(c,
		filepath.Join(kit.ConfigHome(home), "uraioncode"),
		filepath.Join(home, ".config", "uraioncode"),
	)
}

// loopbackProviders returns the configured providers whose baseURL is on this machine
// (LM Studio, Ollama, oMLX, ...), the same test UraionCode's Usage panel uses. Only
// provider ids and hosts are read; keys in the config are never touched.
func loopbackProviders(env *core.Env) map[string]bool {
	out := map[string]bool{}
	for _, dir := range configDirs(env.Home) {
		for _, name := range []string{"config.json", "uraioncode.json", "uraioncode.jsonc"} {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			var cfg struct {
				Provider map[string]struct {
					Options struct {
						BaseURL string `json:"baseURL"`
					} `json:"options"`
				} `json:"provider"`
			}
			if json.Unmarshal(kit.StripJSONC(b), &cfg) != nil {
				continue
			}
			for pid, p := range cfg.Provider {
				if isLoopback(p.Options.BaseURL) {
					out[strings.ToLower(pid)] = true
				}
			}
		}
	}
	return out
}

func isLoopback(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
