package pricing

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// overrides.json: hand-curated fallbacks and aliases layered over LiteLLM's table.
//
//go:embed overrides.json
var defaultOverrides []byte

// LiteLLMURL is the live source of the table: LiteLLM's per-model price list.
const LiteLLMURL = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"

const (
	tableSource = "LiteLLM model_prices_and_context_window.json + CodexBar fallbacks"
	tableUnit   = "usd_per_token; missing cache_read/cache_write = input rate; reasoning priced as output; history = superseded values, each applying to usage before its until"
)

type overrideFile struct {
	Force   []string          `json:"force"`
	Aliases map[string]string `json:"aliases"`
	Models  map[string]Price  `json:"models"`
}

// BuildInfo describes what Build did.
type BuildInfo struct {
	Derived       int      // bare model names derived from routed/dated source keys
	FromOverrides int      // models taken from the overrides file
	Warnings      []string // e.g. an override alias whose target is not in the table
}

// Lower rank wins when several LiteLLM entries map to the same bare model name.
var firstParty = []string{
	"openai", "anthropic", "gemini", "vertex_ai-language-models", "xai", "mistral", "deepseek",
	"moonshot", "minimax", "zai", "cohere_chat", "ai21", "perplexity", "dashscope", "groq",
	"cerebras", "text-completion-openai", "bedrock_converse", "bedrock", "vertex_ai-anthropic_models", "azure",
}

var (
	reDated  = regexp.MustCompile(`(\d{8}|\d{4}-\d{2}-\d{2})`)
	reFamily = regexp.MustCompile(`^claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?$`)
)

func sourceRank(provider string) int {
	for i, p := range firstParty {
		if p == provider {
			return i
		}
	}
	return 100
}

func cleanFloat(f float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 10, 64), 64)
	return v
}

func cleanPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := cleanFloat(*p)
	return &v
}

type candidate struct {
	rank int
	date string
	key  string
	p    Price
}

func (a candidate) betterThan(b candidate) bool {
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.date != b.date {
		return a.date > b.date
	}
	return a.key < b.key
}

// Build makes the latest-price table (Models and Aliases; no history, no version) from
// LiteLLM's model_prices_and_context_window.json and an overrides file (nil = the
// embedded overrides.json). It is the one implementation behind both the generator
// (scripts/genpricing) and the agent's live refresh (Live), so a table built on any
// machine from the same input is the same table. Call Supersede to carry the previous
// table's history over, then Encode.
func Build(litellm, overrides []byte) (*Table, BuildInfo, error) {
	var info BuildInfo
	var loose map[string]json.RawMessage
	if err := json.Unmarshal(litellm, &loose); err != nil {
		return nil, info, fmt.Errorf("source table: %w", err)
	}
	src := make(map[string]map[string]any, len(loose))
	for k, v := range loose {
		var m map[string]any
		if json.Unmarshal(v, &m) == nil {
			src[k] = m
		}
	}
	if overrides == nil {
		overrides = defaultOverrides
	}
	var ov overrideFile
	if err := json.Unmarshal(overrides, &ov); err != nil {
		return nil, info, fmt.Errorf("overrides: %w", err)
	}
	num := func(v any) (float64, bool) {
		f, ok := v.(float64)
		return f, ok
	}

	kept := KeptPrefixes()
	models := map[string]Price{}
	ranks := map[string]int{} // source rank of each bare model key
	derived := map[string]candidate{}

	keys := make([]string, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e := src[k]
		if k == "sample_spec" {
			continue
		}
		mode, _ := e["mode"].(string)
		if mode != "chat" && mode != "completion" && mode != "responses" {
			continue
		}
		in, ok1 := num(e["input_cost_per_token"])
		outp, ok2 := num(e["output_cost_per_token"])
		if !ok1 || !ok2 || (in == 0 && outp == 0) || in < 0 || outp < 0 {
			continue
		}
		p := Price{Input: cleanFloat(in), Output: cleanFloat(outp)}
		if v, ok := num(e["cache_read_input_token_cost"]); ok {
			p.CacheRead = cleanPtr(&v)
		}
		if v, ok := num(e["cache_creation_input_token_cost"]); ok {
			p.CacheWrite = cleanPtr(&v)
		}
		prov, _ := e["litellm_provider"].(string)
		key := strings.ToLower(strings.TrimSpace(k))

		if i := strings.Index(key, "/"); i >= 0 {
			if kept[key[:i]] {
				models[key] = p
			}
		} else if StripRoute(key) == key {
			models[key] = p
			ranks[key] = sourceRank(prov)
		}

		c := candidate{rank: sourceRank(prov), date: reDated.FindString(key), key: key, p: p}
		b1 := StripRoute(key)
		names := []string{b1}
		names = append(names, ClaudeForms(b1)...)
		for _, n := range append([]string(nil), names...) {
			names = append(names, StripDate(n))
		}
		for _, n := range names {
			if n == "" || n == key {
				continue
			}
			if cur, ok := derived[n]; !ok || c.betterThan(cur) {
				derived[n] = c
			}
		}
	}
	for n, c := range derived {
		if _, ok := models[n]; !ok {
			models[n] = c.p
			ranks[n] = c.rank
			info.Derived++
		}
	}
	// A derived alias spelling ("claude-4-sonnet" from an aggregator) defers to the
	// canonical spelling's price when that comes from a more authoritative source. The
	// canonical spelling is settled first, since it may defer in turn ("x-v3-0324" →
	// "x-v3" → "x"): the result must not depend on map order, or the same input would
	// build different tables and every refresh would record a price change.
	settled := map[string]bool{}
	var settle func(n string)
	settle = func(n string) {
		if settled[n] {
			return
		}
		settled[n] = true
		c, ok := derived[n]
		if !ok {
			return
		}
		cn := Canonical(n)
		if cn == n {
			return
		}
		settle(cn)
		if r, ok := ranks[cn]; ok && r < c.rank && ranks[n] == c.rank {
			models[n] = models[cn]
			ranks[n] = r
		}
	}
	for n := range derived {
		settle(n)
	}
	force := map[string]bool{}
	for _, f := range ov.Force {
		force[f] = true
	}
	for k, p := range ov.Models {
		k = strings.ToLower(k)
		if _, ok := models[k]; !ok || force[k] {
			p.Input, p.Output = cleanFloat(p.Input), cleanFloat(p.Output)
			p.CacheRead, p.CacheWrite = cleanPtr(p.CacheRead), cleanPtr(p.CacheWrite)
			models[k] = p
			info.FromOverrides++
		}
	}

	aliases := map[string]string{}
	for a, t := range ov.Aliases {
		if _, ok := models[t]; ok {
			aliases[strings.ToLower(a)] = t
		} else {
			info.Warnings = append(info.Warnings, fmt.Sprintf("alias %s -> %s: target missing", a, t))
		}
	}
	sort.Strings(info.Warnings)
	// Family aliases: "opus"/"sonnet"/"haiku"/"fable"/"mythos" → newest first-party version.
	best := map[string][2]int{}
	famKeys := make([]string, 0, len(models))
	for k := range models {
		famKeys = append(famKeys, k)
	}
	sort.Strings(famKeys)
	for _, k := range famKeys {
		s := reFamily.FindStringSubmatch(k)
		if s == nil {
			continue
		}
		maj, _ := strconv.Atoi(s[2])
		min := 0
		if s[3] != "" {
			min, _ = strconv.Atoi(s[3])
		}
		if min > 20 { // a date-ish suffix, not a minor version
			continue
		}
		cur, ok := best[s[1]]
		if !ok || maj > cur[0] || (maj == cur[0] && min > cur[1]) {
			best[s[1]] = [2]int{maj, min}
			name := fmt.Sprintf("claude-%s-%d", s[1], maj)
			if min > 0 {
				name = fmt.Sprintf("claude-%s-%d-%d", s[1], maj, min)
			}
			aliases[s[1]] = name
			aliases["claude-"+s[1]] = name
		}
	}
	if t, ok := aliases["opus"]; ok {
		aliases["opusplan"] = t
	}
	if len(models) == 0 {
		return nil, info, errors.New("source table has no priced models")
	}
	return &Table{Models: models, Aliases: aliases}, info, nil
}

// Len is the number of superseded prices and alias targets on record.
func (h History) Len() int {
	n := 0
	for _, e := range h.Models {
		n += len(e)
	}
	for _, e := range h.Aliases {
		n += len(e)
	}
	return n
}

// jsonLines serializes a map deterministically, one key per line.
func jsonLines[V any](m map[string]V, indent string) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var body bytes.Buffer
	for i, k := range keys {
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(m[k])
		body.WriteString(indent)
		body.Write(kb)
		body.WriteString(": ")
		body.Write(vb)
		if i < len(keys)-1 {
			body.WriteString(",")
		}
		body.WriteString("\n")
	}
	return body.Bytes()
}

// Encode stamps t as generated at now (version = that date + a hash of the content)
// and returns it in the pricing.json format: deterministic, one model per line.
func (t *Table) Encode(now time.Time) ([]byte, error) {
	now = now.UTC().Truncate(time.Second)
	aliases := t.Aliases
	if aliases == nil {
		aliases = map[string]string{}
	}
	body := jsonLines(t.Models, "    ")
	ab, _ := json.MarshalIndent(aliases, "  ", "  ")
	histModels := jsonLines(t.History.Models, "      ")
	histAliases := jsonLines(t.History.Aliases, "      ")
	h := sha256.New()
	h.Write(body)
	h.Write(ab)
	h.Write(histModels)
	h.Write(histAliases)
	t.Version = now.Format("2006.01.02") + "-" + hex.EncodeToString(h.Sum(nil))[:8]
	t.Generated = now.Format(time.RFC3339)
	t.Source, t.Unit = tableSource, tableUnit

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "{\n  \"version\": %q,\n  \"generated_at\": %q,\n", t.Version, t.Generated)
	fmt.Fprintf(&buf, "  \"source\": %q,\n", t.Source)
	fmt.Fprintf(&buf, "  \"unit\": %q,\n", t.Unit)
	fmt.Fprintf(&buf, "  \"aliases\": %s,\n  \"models\": {\n", ab)
	buf.Write(body)
	buf.WriteString("  },\n  \"history\": {\n    \"aliases\": {\n")
	buf.Write(histAliases)
	buf.WriteString("    },\n    \"models\": {\n")
	buf.Write(histModels)
	buf.WriteString("    }\n  }\n}\n")
	var check Table
	if err := json.Unmarshal(buf.Bytes(), &check); err != nil {
		return nil, fmt.Errorf("serialized table: %w", err)
	}
	if len(check.Models) != len(t.Models) || check.History.Len() != t.History.Len() {
		return nil, errors.New("serialized table does not round-trip")
	}
	return buf.Bytes(), nil
}
