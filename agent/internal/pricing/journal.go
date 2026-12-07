package pricing

import (
	"encoding/json"
	"os"
	"sort"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/state"
)

// Journal gives prices read from a live source (a vendor's model catalog) the same
// guarantee History gives the embedded table: a price change only affects usage from
// the moment this machine first saw it. A live catalog has no history of its own, so
// the journal keeps one locally, in the state dir.
type Journal struct {
	Models map[string][]Observed `json:"models"`
}

// Observed is a price and when this machine first saw it.
type Observed struct {
	From time.Time `json:"from"`
	Price
}

// LoadJournal reads a journal; a missing or unreadable file gives an empty one.
func LoadJournal(path string) *Journal {
	j := &Journal{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, j)
	}
	if j.Models == nil {
		j.Models = map[string][]Observed{}
	}
	for _, o := range j.Models {
		sort.SliceStable(o, func(a, b int) bool { return o[a].From.Before(o[b].From) })
	}
	return j
}

// Save writes the journal (0600, atomic).
func (j *Journal) Save(path string) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return state.WriteFileAtomic(path, b)
}

// Observe records the live prices seen at now and reports whether any was new or
// changed. Models missing from live keep their last known price.
func (j *Journal) Observe(now time.Time, live map[string]Price) bool {
	if j.Models == nil {
		j.Models = map[string][]Observed{}
	}
	changed := false
	for k, p := range live {
		o := j.Models[k]
		if n := len(o); n > 0 && (o[n-1].Price.Equal(p) || !now.After(o[n-1].From)) {
			continue
		}
		j.Models[k] = append(o, Observed{From: now.UTC(), Price: p})
		changed = true
	}
	return changed
}

// PriceAt is the price in effect for model at the given time: the last one observed
// at or before it. Usage older than the first observation gets the first observed
// price (the best information there is).
func (j *Journal) PriceAt(model string, at time.Time) (Price, bool) {
	o := j.Models[model]
	if len(o) == 0 {
		return Price{}, false
	}
	p := o[0].Price
	for _, e := range o[1:] {
		if e.From.After(at) {
			break
		}
		p = e.Price
	}
	return p, true
}
