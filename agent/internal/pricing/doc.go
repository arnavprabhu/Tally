// Package pricing is the API-list-price table used to compute API-equivalent cost.
// CONTRACT signature (owned by the agent-core worker, used by all providers):
//
//	func Cost(provider, model string, t core.Tokens) float64
//
// Implementation lives in pricing.go + embedded pricing.json.
package pricing
