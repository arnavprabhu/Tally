package all

// LLM API platforms (balances, credits, plan quotas, usage via API key / session).
// See agent/docs/providers/llmapis.md.
import (
	_ "github.com/arnavprabhu/tally/agent/internal/providers/alibaba"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/chutes"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/deepinfra"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/deepseek"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/doubao"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/fireworks"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/grok"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/groq"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/kimi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/longcat"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/mimo"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/minimax"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/mistral"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/moonshot"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/nous"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/ollama"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/openrouter"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/perplexity"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/qwencloud"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/sakana"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/stepfun"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/synthetic"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/venice"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/xai"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/zai"
)
