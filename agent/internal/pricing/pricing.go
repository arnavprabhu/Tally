package pricing

import "github.com/arnavprabhu/tally/agent/internal/core"

// Cost returns the API-equivalent USD cost of the given tokens for a model.
// STUB — the agent-core worker replaces this with the embedded pricing table.
// Signature is a CONTRACT; do not change.
func Cost(provider, model string, t core.Tokens) float64 {
	return costImpl(provider, model, t)
}

var costImpl = func(provider, model string, t core.Tokens) float64 { return 0 }
