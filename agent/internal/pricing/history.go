package pricing

import "time"

// Equal reports whether two prices charge the same for every token kind.
func (p Price) Equal(q Price) bool {
	same := func(a, b *float64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	}
	return p.Input == q.Input && p.Output == q.Output && same(p.CacheRead, q.CacheRead) && same(p.CacheWrite, q.CacheWrite)
}

// Supersede makes next the successor of prev as of the given time: next keeps all of
// prev's history and gains an entry (Until = at) for every model price and alias
// target that next changes or drops. Usage before at therefore keeps resolving exactly
// as it did under prev. Keys that are new in next get no entry (see History).
//
// The table generator calls this on every regeneration, so a price change in the
// source only ever affects usage from the regeneration onward. To declare a change a
// correction of a wrong price instead, delete its entry from pricing.json by hand.
func Supersede(prev, next *Table, at time.Time) {
	at = at.UTC()
	h := History{Models: map[string][]PastPrice{}, Aliases: map[string][]PastAlias{}}
	for k, e := range prev.History.Models {
		h.Models[k] = append([]PastPrice(nil), e...)
	}
	for k, e := range prev.History.Aliases {
		h.Aliases[k] = append([]PastAlias(nil), e...)
	}
	for k, old := range prev.Models {
		if cur, ok := next.Models[k]; !ok || !cur.Equal(old) {
			h.Models[k] = append(h.Models[k], PastPrice{Until: at, Price: old})
		}
	}
	for k, old := range prev.Aliases {
		if cur, ok := next.Aliases[k]; !ok || cur != old {
			h.Aliases[k] = append(h.Aliases[k], PastAlias{Until: at, Target: old})
		}
	}
	next.History = h
}
