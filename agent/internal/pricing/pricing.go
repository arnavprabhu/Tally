package pricing

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"sync"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

//go:embed pricing.json
var embedded []byte

// Price is USD per token. Nil cache rates fall back to the input rate.
type Price struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`
}

// Table is the on-disk/embedded format (also served at /api/pricing).
type Table struct {
	Version   string            `json:"version"`
	Generated string            `json:"generated_at"`
	Source    string            `json:"source"`
	Unit      string            `json:"unit"`
	Aliases   map[string]string `json:"aliases"`
	Models    map[string]Price  `json:"models"`
}

type lookupResult struct {
	key string
	p   Price
	ok  bool
}

var (
	loadOnce sync.Once
	table    *Table
	bareKeys []string // keys without '/', longest first (for prefix fallback)
	memo     sync.Map // provider+"\x00"+model -> lookupResult
)

func load() {
	loadOnce.Do(func() {
		t := &Table{}
		if err := json.Unmarshal(embedded, t); err != nil || t.Models == nil {
			t = &Table{Version: "invalid", Models: map[string]Price{}, Aliases: map[string]string{}}
		}
		table = t
		for k := range t.Models {
			if !strings.Contains(k, "/") && len(k) >= 4 {
				bareKeys = append(bareKeys, k)
			}
		}
		sort.Slice(bareKeys, func(i, j int) bool {
			if len(bareKeys[i]) != len(bareKeys[j]) {
				return len(bareKeys[i]) > len(bareKeys[j])
			}
			return bareKeys[i] < bareKeys[j]
		})
	})
}

// Cost returns the API-equivalent USD cost of the given tokens for a model.
// Signature is a CONTRACT; do not change. See package doc for token semantics.
func Cost(provider, model string, t core.Tokens) float64 {
	return costImpl(provider, model, t)
}

var costImpl = func(provider, model string, t core.Tokens) float64 {
	p, _, ok := Lookup(provider, model)
	if !ok {
		return 0
	}
	return p.Cost(t)
}

// Cost prices tokens with this price (see package doc).
func (p Price) Cost(t core.Tokens) float64 {
	cr, cw := p.Input, p.Input
	if p.CacheRead != nil {
		cr = *p.CacheRead
	}
	if p.CacheWrite != nil {
		cw = *p.CacheWrite
	}
	c := float64(nonNeg(t.Input))*p.Input +
		float64(nonNeg(t.Output)+nonNeg(t.Reasoning))*p.Output +
		float64(nonNeg(t.CacheRead))*cr +
		float64(nonNeg(t.CacheWrite))*cw
	return c
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

// Version returns the embedded table version.
func Version() string { load(); return table.Version }

// Raw returns the embedded pricing.json bytes.
func Raw() []byte { return embedded }

// Lookup resolves a model name to a price. Returns the matched table key.
func Lookup(provider, model string) (Price, string, bool) {
	load()
	mk := provider + "\x00" + model
	if v, ok := memo.Load(mk); ok {
		r := v.(lookupResult)
		return r.p, r.key, r.ok
	}
	r := resolve(provider, model)
	memo.Store(mk, r)
	return r.p, r.key, r.ok
}

func resolve(provider, model string) lookupResult {
	cands := candidates(provider, model)
	if len(cands) == 0 {
		return lookupResult{}
	}
	try := func(k string) (lookupResult, bool) {
		if p, ok := table.Models[k]; ok {
			return lookupResult{key: k, p: p, ok: true}, true
		}
		if a, ok := table.Aliases[k]; ok {
			if p, ok := table.Models[a]; ok {
				return lookupResult{key: a, p: p, ok: true}, true
			}
		}
		return lookupResult{}, false
	}
	for _, c := range cands {
		if r, ok := try(c); ok {
			return r
		}
	}
	// Prefix fallback: "gpt-5-codex-high" → "gpt-5-codex", "claude-opus-4-5-thinking" → "claude-opus-4-5".
	for _, c := range cands {
		if strings.Contains(c, "/") {
			continue
		}
		for _, k := range bareKeys {
			if len(k) < len(c) && strings.HasPrefix(c, k) {
				if next := c[len(k)]; next == '-' || next == ':' || next == '_' {
					if r, ok := try(k); ok {
						return r
					}
				}
			}
		}
	}
	// Family fallback for bare Claude family names ("opus", "claude-sonnet-thinking").
	last := cands[len(cands)-1]
	for _, fam := range []string{"opus", "sonnet", "haiku", "fable", "mythos"} {
		if strings.Contains(last, fam) && (last == fam || strings.Contains(last, "claude")) {
			if r, ok := try(fam); ok {
				return r
			}
		}
	}
	return lookupResult{}
}
