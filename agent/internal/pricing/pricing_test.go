package pricing

import (
	"math"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9*math.Max(1, math.Abs(b)) }

func TestVersion(t *testing.T) {
	if v := Version(); v == "" || v == "invalid" || v == "bootstrap" {
		t.Fatalf("bad version %q", v)
	}
}

func TestLookups(t *testing.T) {
	cases := []struct {
		provider, model string
		in, out         float64
	}{
		// Claude
		{"claude", "claude-sonnet-4-5-20250929", 3e-6, 1.5e-5},
		{"claude", "claude-sonnet-4-5", 3e-6, 1.5e-5},
		{"claude", "claude-sonnet-4.5", 3e-6, 1.5e-5},
		{"cursor", "claude-4.5-sonnet-thinking", 3e-6, 1.5e-5},
		{"cursor", "claude-4-sonnet", 3e-6, 1.5e-5},
		{"claude", "anthropic/claude-opus-4-5", 5e-6, 2.5e-5},
		{"claude", "claude-opus-4-1-20250805", 1.5e-5, 7.5e-5},
		{"claude", "claude-opus-4-1", 1.5e-5, 7.5e-5},
		{"bedrock", "us.anthropic.claude-sonnet-4-5-20250929-v1:0", 3e-6, 1.5e-5},
		{"vertexai", "claude-opus-4-5@20251101", 5e-6, 2.5e-5},
		{"claude", "claude-haiku-4-5-20251001", 1e-6, 5e-6},
		{"claude", "claude-3-5-haiku-20241022", 8e-7, 4e-6},
		{"claude", "claude-sonnet-4-5[1m]", 3e-6, 1.5e-5},
		// OpenAI / Codex
		{"codex", "gpt-5", 1.25e-6, 1e-5},
		{"codex", "gpt-5-codex", 1.25e-6, 1e-5},
		{"codex", "gpt-5.1-codex-max", 1.25e-6, 1e-5},
		{"codex", "gpt-5-codex-high", 1.25e-6, 1e-5},
		{"codex", "openai/gpt-5-mini", 2.5e-7, 2e-6},
		{"codex", "gpt-5.6", 5e-6, 3e-5},
		{"openai", "gpt-4o-2024-08-06", 2.5e-6, 1e-5},
		// Gemini
		{"gemini", "gemini-2.5-pro", 1.25e-6, 1e-5},
		{"gemini", "models/gemini-2.5-pro", 1.25e-6, 1e-5},
		{"gemini", "gemini-2.5-flash", 3e-7, 2.5e-6},
	}
	for _, c := range cases {
		p, key, ok := Lookup(c.provider, c.model)
		if !ok {
			t.Errorf("%s/%s: not found", c.provider, c.model)
			continue
		}
		if !approx(p.Input, c.in) || !approx(p.Output, c.out) {
			t.Errorf("%s/%s → %s: got in=%g out=%g, want in=%g out=%g", c.provider, c.model, key, p.Input, p.Output, c.in, c.out)
		}
	}
}

func TestFamilyAliases(t *testing.T) {
	for _, m := range []string{"opus", "sonnet", "haiku", "claude-sonnet"} {
		if _, key, ok := Lookup("claude", m); !ok {
			t.Errorf("%s: no alias", m)
		} else if key == "" {
			t.Errorf("%s: empty key", m)
		}
	}
}

func TestUnknownIsZero(t *testing.T) {
	tok := core.Tokens{Input: 1000, Output: 1000}
	for _, m := range []string{"", "totally-made-up-model-xyz", "<synthetic>"} {
		if c := Cost("claude", m, tok); c != 0 {
			t.Errorf("%q: cost %g, want 0", m, c)
		}
	}
}

func TestCostFormula(t *testing.T) {
	// claude-sonnet-4-5: in 3e-6, out 1.5e-5, cache read 3e-7, cache write 3.75e-6
	tok := core.Tokens{Input: 1_000_000, Output: 100_000, CacheRead: 2_000_000, CacheWrite: 400_000, Reasoning: 50_000}
	got := Cost("claude", "claude-sonnet-4-5", tok)
	want := 1e6*3e-6 + (100_000+50_000)*1.5e-5 + 2e6*3e-7 + 400_000*3.75e-6
	if !approx(got, want) {
		t.Fatalf("cost %g want %g", got, want)
	}
	// Codex: gpt-5 has no cache_write → input rate; reasoning priced at output.
	tok = core.Tokens{Input: 1000, CacheRead: 9000, Output: 500, Reasoning: 0}
	got = Cost("codex", "gpt-5-codex", tok)
	want = 1000*1.25e-6 + 9000*1.25e-7 + 500*1e-5
	if !approx(got, want) {
		t.Fatalf("codex cost %g want %g", got, want)
	}
	// Negative tokens are ignored.
	if c := Cost("codex", "gpt-5", core.Tokens{Input: -5}); c != 0 {
		t.Fatalf("negative tokens cost %g", c)
	}
}

func TestCanonical(t *testing.T) {
	cases := map[string]string{
		"anthropic/claude-sonnet-4.5":                    "claude-sonnet-4-5",
		"us.anthropic.claude-3-5-sonnet-20241022-v2:0":   "claude-3-5-sonnet",
		"openrouter/anthropic/claude-opus-4-5:thinking":  "claude-opus-4-5",
		"gpt-4o-mini-2024-07-18":                         "gpt-4o-mini",
		"claude-4-opus":                                  "claude-opus-4",
		"vertex_ai/claude-3-5-sonnet@20240620":           "claude-3-5-sonnet",
		"models/gemini-2.5-pro":                          "gemini-2.5-pro",
		"deepseek/deepseek-chat:free":                    "deepseek-chat",
		"claude-sonnet-3-5":                              "claude-3-5-sonnet",
		"Claude-Sonnet-4-5-20250929":                     "claude-sonnet-4-5",
		"meta-llama/llama-3.3-70b-instruct":              "llama-3.3-70b-instruct",
		"fireworks_ai/accounts/fireworks/models/kimi-k2": "kimi-k2",
	}
	for in, want := range cases {
		if got := Canonical(in); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewestModelPrices(t *testing.T) {
	cases := map[string]float64{ // model -> USD per 1M input tokens
		"claude-fable-5-2":       8,
		"claude-mythos-5-2":      8,
		"claude-mythos-5-2-fast": 16,
		"claude-opus-5-5":        4,
		"claude-sonnet-5-5":      2,
		"claude-haiku-5-5":       0.1,
		"fable":                  8,
		"mythos":                 8,
		"claude-3-haiku":         0.25,
		"gpt-6.1-terra":          1,
	}
	for m, want := range cases {
		p, _, ok := Lookup("", m)
		if !ok {
			t.Errorf("%s: no price", m)
			continue
		}
		if got := p.Input * 1e6; got < want*0.999 || got > want*1.001 {
			t.Errorf("%s: input = %g/M, want %g/M", m, got, want)
		}
	}
}
