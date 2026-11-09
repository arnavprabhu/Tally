// Command genpricing builds agent/internal/pricing/pricing.json from LiteLLM's
// model_prices_and_context_window.json plus scripts/pricing-overrides.json.
//
//	go run ./scripts/genpricing -in litellm.json -overrides scripts/pricing-overrides.json -out internal/pricing/pricing.json
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

type override struct {
	Comment string                   `json:"_comment"`
	Force   []string                 `json:"force"`
	Aliases map[string]string        `json:"aliases"`
	Models  map[string]pricing.Price `json:"models"`
}

// Lower rank wins when several LiteLLM entries map to the same bare model name.
var firstParty = []string{
	"openai", "anthropic", "gemini", "vertex_ai-language-models", "xai", "mistral", "deepseek",
	"moonshot", "minimax", "zai", "cohere_chat", "ai21", "perplexity", "dashscope", "groq",
	"cerebras", "text-completion-openai", "bedrock_converse", "bedrock", "vertex_ai-anthropic_models", "azure",
}

var reDated = regexp.MustCompile(`(\d{8}|\d{4}-\d{2}-\d{2})`)

func rank(provider string) int {
	for i, p := range firstParty {
		if p == provider {
			return i
		}
	}
	return 100
}

func num(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

func clean(f float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 10, 64), 64)
	return v
}

func cleanPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := clean(*p)
	return &v
}

type cand struct {
	rank int
	date string
	key  string
	p    pricing.Price
}

func better(a, b cand) bool { // a better than b
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.date != b.date {
		return a.date > b.date
	}
	return a.key < b.key
}

func main() {
	in := flag.String("in", "", "LiteLLM model_prices_and_context_window.json")
	ovPath := flag.String("overrides", "scripts/pricing-overrides.json", "overrides json")
	out := flag.String("out", "internal/pricing/pricing.json", "output path")
	flag.Parse()
	if *in == "" {
		fmt.Fprintln(os.Stderr, "-in required")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*in)
	must(err)
	var src map[string]map[string]any
	{
		var loose map[string]json.RawMessage
		must(json.Unmarshal(raw, &loose))
		src = map[string]map[string]any{}
		for k, v := range loose {
			var m map[string]any
			if json.Unmarshal(v, &m) == nil {
				src[k] = m
			}
		}
	}
	var ov override
	if b, err := os.ReadFile(*ovPath); err == nil {
		must(json.Unmarshal(b, &ov))
	}

	kept := pricing.KeptPrefixes()
	models := map[string]pricing.Price{}
	ranks := map[string]int{} // source rank of each bare model key
	derived := map[string]cand{}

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
		p := pricing.Price{Input: clean(in), Output: clean(outp)}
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
		} else if pricing.StripRoute(key) == key {
			models[key] = p
			ranks[key] = rank(prov)
		}

		c := cand{rank: rank(prov), date: reDated.FindString(key), key: key, p: p}
		b1 := pricing.StripRoute(key)
		names := []string{b1}
		names = append(names, pricing.ClaudeForms(b1)...)
		for _, n := range append([]string(nil), names...) {
			names = append(names, pricing.StripDate(n))
		}
		for _, n := range names {
			if n == "" || n == key {
				continue
			}
			if cur, ok := derived[n]; !ok || better(c, cur) {
				derived[n] = c
			}
		}
	}
	nDerived := 0
	for n, c := range derived {
		if _, ok := models[n]; !ok {
			models[n] = c.p
			ranks[n] = c.rank
			nDerived++
		}
	}
	// A derived alias spelling ("claude-4-sonnet" from an aggregator) defers to the
	// canonical spelling's price when that comes from a more authoritative source.
	for n, c := range derived {
		if cn := pricing.Canonical(n); cn != n {
			if r, ok := ranks[cn]; ok && r < c.rank && ranks[n] == c.rank {
				models[n] = models[cn]
				ranks[n] = r
			}
		}
	}
	force := map[string]bool{}
	for _, f := range ov.Force {
		force[f] = true
	}
	nOv := 0
	for k, p := range ov.Models {
		k = strings.ToLower(k)
		if _, ok := models[k]; !ok || force[k] {
			p.Input, p.Output = clean(p.Input), clean(p.Output)
			p.CacheRead, p.CacheWrite = cleanPtr(p.CacheRead), cleanPtr(p.CacheWrite)
			models[k] = p
			nOv++
		}
	}

	aliases := map[string]string{}
	for a, t := range ov.Aliases {
		if _, ok := models[t]; ok {
			aliases[strings.ToLower(a)] = t
		} else {
			fmt.Fprintf(os.Stderr, "warning: alias %s -> %s: target missing\n", a, t)
		}
	}
	// Family aliases: "opus"/"sonnet"/"haiku"/"fable"/"mythos" → newest first-party version.
	reFam := regexp.MustCompile(`^claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?$`)
	best := map[string][2]int{}
	for k := range models {
		s := reFam.FindStringSubmatch(k)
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

	// Serialize deterministically: one model per line.
	mk := make([]string, 0, len(models))
	for k := range models {
		mk = append(mk, k)
	}
	sort.Strings(mk)
	var body bytes.Buffer
	for i, k := range mk {
		kb, _ := json.Marshal(k)
		pb, _ := json.Marshal(models[k])
		body.WriteString("    ")
		body.Write(kb)
		body.WriteString(": ")
		body.Write(pb)
		if i < len(mk)-1 {
			body.WriteString(",")
		}
		body.WriteString("\n")
	}
	ab, _ := json.MarshalIndent(aliases, "  ", "  ")
	h := sha256.New()
	h.Write(body.Bytes())
	h.Write(ab)
	sum := hex.EncodeToString(h.Sum(nil))[:8]
	now := time.Now().UTC()
	version := now.Format("2006.01.02") + "-" + sum

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "{\n  \"version\": %q,\n  \"generated_at\": %q,\n", version, now.Format(time.RFC3339))
	fmt.Fprintf(&buf, "  \"source\": %q,\n", "LiteLLM model_prices_and_context_window.json + CodexBar fallbacks")
	fmt.Fprintf(&buf, "  \"unit\": %q,\n", "usd_per_token; missing cache_read/cache_write = input rate; reasoning priced as output")
	fmt.Fprintf(&buf, "  \"aliases\": %s,\n  \"models\": {\n", ab)
	buf.Write(body.Bytes())
	buf.WriteString("  }\n}\n")
	var check pricing.Table
	must(json.Unmarshal(buf.Bytes(), &check))
	must(os.WriteFile(*out, buf.Bytes(), 0o644))
	fmt.Printf("wrote %s: %d models (%d derived, %d from overrides), %d aliases, version %s\n",
		*out, len(models), nDerived, nOv, len(aliases), version)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "genpricing:", err)
		os.Exit(1)
	}
}
