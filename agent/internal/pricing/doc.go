// Package pricing is the API-list-price table used to compute API-equivalent cost.
// CONTRACT signature (owned by the agent-core worker, used by all providers):
//
//	func Cost(provider, model string, t core.Tokens) float64
//
// The table is pricing.json (embedded), generated from LiteLLM's
// model_prices_and_context_window.json plus hand-curated fallbacks taken from
// CodexBar (agent/scripts/pricing-overrides.json). Regenerate with
// agent/scripts/update-pricing.sh, which also copies it to web/public/pricing.json.
//
// Token semantics expected by Cost (providers must map their source into these):
//
//   - Input      = uncached prompt tokens ONLY. OpenAI/Codex report input_tokens with
//     cached tokens as a subset — providers must pass Input = input - cached.
//     Anthropic already reports input_tokens exclusive of cache.
//   - CacheRead  = cached prompt tokens (priced at cache_read, or the input rate if the
//     model has no cache price).
//   - CacheWrite = cache-creation tokens (priced at cache_write, or the input rate).
//   - Output     = visible output tokens.
//   - Reasoning  = reasoning/thinking tokens NOT already counted in Output, priced at the
//     output rate. Codex/OpenAI output_tokens already INCLUDE reasoning: those providers
//     must either leave Reasoning=0 or set Output = output - reasoning; never count the
//     same tokens in both fields.
//
// Long-context tiers (>200k / >272k prompt pricing) are intentionally NOT applied: Cost
// is also called on aggregated hourly/daily totals where a per-request threshold is
// meaningless. Base-tier prices are used everywhere.
//
// Unknown models cost 0.
package pricing
