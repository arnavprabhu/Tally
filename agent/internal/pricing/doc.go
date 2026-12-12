// Package pricing is the API-list-price table used to compute API-equivalent cost.
// All usage is priced through one function:
//
//	func CostAt(provider, model string, at time.Time, t core.Tokens) float64
//
// The table is built by Build from LiteLLM's model_prices_and_context_window.json plus
// hand-curated fallbacks taken from CodexBar (overrides.json). A copy is embedded
// (pricing.json; regenerate with agent/scripts/update-pricing.sh, which also copies it
// to web/public/pricing.json), and each machine keeps its own up to date: Live fetches
// the same source at the start of every sync, builds the table with the same code and
// saves it in the state dir, where it replaces the embedded one as the active table.
//
// # Prices are a function of when the usage happened
//
// Prices change, and the agent re-reads old usage all the time (the 48h overlap on
// every sync, the 90-day scan of a fresh install, a second machine). So cost must not
// depend on when the usage is processed: CostAt takes the time of the usage and
// answers with the price in effect then. pricing.json keeps the latest prices in
// "models"/"aliases" and every superseded value in "history", each with the time it
// stopped applying ("until"). The generator maintains that history itself (see
// Supersede): whatever a regeneration changes or drops is dated at the regeneration,
// which is the earliest moment any agent could have charged the new price. The result
// is that a price change only ever affects usage after it, and every machine and
// every re-sync computes the same cost for the same usage.
//
// Rules that follow from this:
//   - Providers call CostAt (or cliagentkit.CostOf) with the event's own time. The
//     untimed Cost and Lookup always use the latest price and must not be used for
//     usage (TestNoUntimedPricingOfUsage enforces it).
//   - A model that is new to the table has no history, so its first known price also
//     covers earlier usage that was recorded at $0.
//   - History entries are never edited or removed by tooling. To declare that a change
//     was the correction of a wrong price (and should re-price old usage on the next
//     re-read), delete its entry from pricing.json by hand.
//   - Live prices follow the same rule, per machine: Live dates every change at the
//     refresh that first saw it, and always builds on the table it saved last.
//   - Build must be deterministic. If the same source could build two tables, every
//     refresh would look like a price change (TestBuildIsDeterministic).
//   - Prices read live from a single vendor's catalog have no history of their own;
//     keep one per machine with Journal.
//
// Token semantics expected by CostAt (providers must map their source into these):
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
// Long-context tiers (>200k / >272k prompt pricing) are intentionally NOT applied: CostAt
// is also called on aggregated hourly/daily totals where a per-request threshold is
// meaningless. Base-tier prices are used everywhere.
//
// Unknown models cost 0.
package pricing
