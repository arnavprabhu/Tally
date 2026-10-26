package pricing

import (
	"regexp"
	"strings"
)

// Model-name normalisation shared by the runtime lookup and the table generator
// (agent/scripts/genpricing).

var (
	reBedrockVersion = regexp.MustCompile(`-v\d+(:\d+)?$`)
	reColonSuffix    = regexp.MustCompile(`:[a-z][a-z0-9_-]*$`)
	reBracketSuffix  = regexp.MustCompile(`\[[^\]]*\]$`)
	reParenSuffix    = regexp.MustCompile(`\s*\([^)]*\)$`)
	reRegionPrefix   = regexp.MustCompile(`^(us|eu|apac|ap|global|au|jp|ca|us-gov|in)\.`)
	reVendorPrefix   = regexp.MustCompile(`^(anthropic|meta|amazon|mistral|cohere|ai21|deepseek|openai|qwen|writer|moonshot|moonshotai|minimax|google|nvidia|zai|xai)\.`)
	reDateSuffix     = regexp.MustCompile(`-(\d{8}|\d{4}-\d{2}-\d{2}|\d{4})$`)
	reDigitDot       = regexp.MustCompile(`(\d)\.(\d)`)
	reClaudeVerFirst = regexp.MustCompile(`^claude-(\d+(?:-\d+)?)-(opus|sonnet|haiku)(.*)$`)
	reClaudeFamFirst = regexp.MustCompile(`^claude-(opus|sonnet|haiku)-(3(?:-\d)?)(-.*)?$`)
)

// StripRoute removes routing decorations: vendor/router path prefixes ("openai/",
// "openrouter/anthropic/"), Gemini "models/", Bedrock region+vendor prefixes and
// "-v1:0" suffixes, Vertex "@date" suffixes, ":free"/":thinking" tags and "[1m]".
func StripRoute(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	m = reParenSuffix.ReplaceAllString(m, "")
	m = reBracketSuffix.ReplaceAllString(m, "")
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if i := strings.Index(m, "@"); i > 0 {
		m = m[:i]
	}
	m = reBedrockVersion.ReplaceAllString(m, "")
	m = reColonSuffix.ReplaceAllString(m, "")
	m = reBedrockVersion.ReplaceAllString(m, "")
	m = reRegionPrefix.ReplaceAllString(m, "")
	m = reVendorPrefix.ReplaceAllString(m, "")
	return strings.TrimSpace(m)
}

// StripDate removes a trailing release date ("-20250929", "-2025-04-14", "-0613")
// and "-latest".
func StripDate(m string) string {
	m = strings.TrimSuffix(m, "-latest")
	return reDateSuffix.ReplaceAllString(m, "")
}

// ClaudeForms returns canonical spellings for Claude model names:
// dots → dashes ("claude-sonnet-4.5" → "claude-sonnet-4-5") and both orderings of
// version/family ("claude-4-sonnet" ↔ "claude-sonnet-4", "claude-sonnet-3-5" ↔ "claude-3-5-sonnet").
func ClaudeForms(m string) []string {
	if !strings.Contains(m, "claude") {
		return nil
	}
	d := reDigitDot.ReplaceAllString(m, "$1-$2")
	out := []string{d}
	if s := reClaudeVerFirst.FindStringSubmatch(d); s != nil {
		if !strings.HasPrefix(s[1], "3") {
			out = append(out, "claude-"+s[2]+"-"+s[1]+s[3])
		}
	}
	if s := reClaudeFamFirst.FindStringSubmatch(d); s != nil {
		out = append(out, "claude-"+s[2]+"-"+s[1]+s[3])
	}
	return out
}

// Canonical returns the most normalised bare form of a model name
// (route stripped, Claude spelling fixed, date stripped).
func Canonical(m string) string {
	m = StripRoute(m)
	if f := ClaudeForms(m); len(f) > 0 {
		m = f[len(f)-1]
	}
	return StripDate(m)
}

func candidates(provider, model string) []string {
	m0 := strings.ToLower(strings.TrimSpace(model))
	if m0 == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if p := providerPrefix[strings.ToLower(provider)]; p != "" {
		add(p + "/" + m0)
		add(p + "/" + StripRoute(m0))
	}
	add(m0)
	m1 := StripRoute(m0)
	add(m1)
	forms := append([]string{m1}, ClaudeForms(m1)...)
	for _, f := range forms {
		add(f)
	}
	for _, f := range forms {
		add(StripDate(f))
	}
	return out
}

// providerPrefix maps Tally provider ids to LiteLLM route prefixes whose prices are
// kept verbatim in pricing.json (hosted-model prices differ from first-party).
var providerPrefix = map[string]string{
	"openrouter":  "openrouter",
	"groq":        "groq",
	"fireworks":   "fireworks_ai",
	"deepinfra":   "deepinfra",
	"deepseek":    "deepseek",
	"mistral":     "mistral",
	"xai":         "xai",
	"grok":        "xai",
	"perplexity":  "perplexity",
	"moonshot":    "moonshot",
	"kimi":        "moonshot",
	"minimax":     "minimax",
	"zai":         "zai",
	"gemini":      "gemini",
	"vertexai":    "vertex_ai",
	"azureopenai": "azure",
	"bedrock":     "bedrock",
	"replicate":   "replicate",
	"alibaba":     "dashscope",
	"qwencloud":   "qwencloud",
	"doubao":      "volcengine",
	"vercel":      "vercel_ai_gateway",
	"opencodego":  "opencode_go",
	"together":    "together_ai",
	"cerebras":    "cerebras",
	"nebius":      "nebius",
}

// KeptPrefixes lists the LiteLLM prefixes whose prefixed keys are kept in pricing.json.
func KeptPrefixes() map[string]bool {
	out := map[string]bool{}
	for _, v := range providerPrefix {
		out[v] = true
	}
	return out
}
