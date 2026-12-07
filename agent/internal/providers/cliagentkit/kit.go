// Package cliagentkit holds helpers shared by the CLI-coding-agent providers
// (gemini, opencode, opencodego, pi, amp, factory, kilo, kiro, xkiro, qoder, copilot).
//
// Everything here is read-only with respect to the vendor tools: files are opened
// read-only, SQLite databases with mode=ro, and tokens are never refreshed or written.
package cliagentkit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

/* ───────── filesystem ───────── */

// Exists reports whether path exists (file or dir).
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// IsDir reports whether path is an existing directory.
func IsDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// AnyExists returns true when at least one path exists.
func AnyExists(paths ...string) bool {
	for _, p := range paths {
		if p != "" && Exists(p) {
			return true
		}
	}
	return false
}

// DataHome returns $XDG_DATA_HOME (when absolute) or ~/.local/share.
func DataHome(home string) string {
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); filepath.IsAbs(v) {
		return v
	}
	return filepath.Join(home, ".local", "share")
}

// ConfigHome returns $XDG_CONFIG_HOME (when absolute) or ~/.config.
func ConfigHome(home string) string {
	if v := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); filepath.IsAbs(v) {
		return v
	}
	return filepath.Join(home, ".config")
}

// ExpandHome expands a leading "~/" using home.
func ExpandHome(home, p string) string {
	p = strings.TrimSpace(p)
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// WalkFiles returns all regular files under root whose name satisfies match.
// Missing roots return nil. Symlinked directories are not followed.
func WalkFiles(root string, match func(name string) bool) []string {
	var out []string
	if !IsDir(root) {
		return nil
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() && match(d.Name()) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// LookPath finds an executable named name on $PATH or in extra dirs.
func LookPath(name string, extraDirs ...string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range extraDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// ReadJSON decodes a JSON (or JSONC) file into v.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(StripJSONC(data), v)
}

// StripJSONC removes // and /* */ comments and trailing commas outside of strings.
func StripJSONC(b []byte) []byte {
	if !bytes.Contains(b, []byte("//")) && !bytes.Contains(b, []byte("/*")) && !bytes.Contains(b, []byte(",")) {
		return b
	}
	out := make([]byte, 0, len(b))
	inStr, esc := false, false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			out = append(out, c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			if i < len(b) {
				out = append(out, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if c == ',' {
			// drop trailing comma before } or ]
			j := i + 1
			for j < len(b) && (b[j] == ' ' || b[j] == '\t' || b[j] == '\n' || b[j] == '\r') {
				j++
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// ReadDotEnv reads KEY=value / export KEY=value lines and returns the value for key.
func ReadDotEnv(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		return v
	}
	return ""
}

/* ───────── loose JSON value helpers ───────── */

// Get walks nested maps: Get(m, "a", "b") == m["a"]["b"].
func Get(v any, path ...string) any {
	cur := v
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	return cur
}

// Map returns v as a map (or nil).
func Map(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// Float converts a JSON number / numeric string to float64.
func Float(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// Int converts a JSON number / numeric string to int64 (negative values → false).
func Int(v any) (int64, bool) {
	f, ok := Float(v)
	if !ok || f < 0 || f > math.MaxInt64/2 {
		return 0, false
	}
	return int64(f), true
}

// IntOr returns Int(v) or 0.
func IntOr(v any) int64 { n, _ := Int(v); return n }

// FirstInt returns the first key in m holding a non-negative integer.
func FirstInt(m map[string]any, keys ...string) (int64, bool) {
	for _, k := range keys {
		if n, ok := Int(m[k]); ok {
			return n, true
		}
	}
	return 0, false
}

// FirstFloat returns the first key in m holding a number.
func FirstFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if f, ok := Float(m[k]); ok {
			return f, true
		}
	}
	return 0, false
}

// Str returns v as a trimmed string ("" when not a string).
func Str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// FirstStr returns the first non-empty string value among keys.
func FirstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := Str(m[k]); s != "" {
			return s
		}
	}
	return ""
}

// ParseTime parses RFC3339 strings, date-only strings and epoch numbers (s or ms).
func ParseTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC(), true
			}
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return EpochTime(f)
		}
	default:
		if f, ok := Float(v); ok {
			return EpochTime(f)
		}
	}
	return time.Time{}, false
}

// EpochTime converts seconds or milliseconds since epoch.
func EpochTime(f float64) (time.Time, bool) {
	if f <= 0 {
		return time.Time{}, false
	}
	if f > 1e14 { // microseconds
		f /= 1e6
	} else if f > 1e11 { // milliseconds
		f /= 1e3
	}
	sec, frac := math.Modf(f)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC(), true
}

// TimePtr returns &t or nil for the zero time.
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

/* ───────── results ───────── */

// CostOf returns the recorded cost when positive, else the API-equivalent estimate at
// the price in effect when the tokens were used (at).
func CostOf(provider, model string, at time.Time, t core.Tokens, recorded float64) float64 {
	if recorded > 0 && !math.IsNaN(recorded) && !math.IsInf(recorded, 0) {
		return recorded
	}
	return pricing.CostAt(provider, model, at, t)
}

// SplitReasoning converts an output count that INCLUDES reasoning into
// (output excluding reasoning, reasoning) so Tokens.Total doesn't double count.
func SplitReasoning(outputInclusive, reasoning int64) (int64, int64) {
	if reasoning <= 0 {
		return outputInclusive, 0
	}
	if reasoning > outputInclusive {
		return 0, outputInclusive
	}
	return outputInclusive - reasoning, reasoning
}

// FilterSince drops events outside [env.Since, env.Now+1h].
func FilterSince(env *core.Env, events []core.UsageEvent) []core.UsageEvent {
	out := events[:0:0]
	limit := time.Time{}
	if !env.Now.IsZero() {
		limit = env.Now.Add(time.Hour)
	}
	for _, e := range events {
		if e.Time.IsZero() {
			continue
		}
		if !env.Since.IsZero() && e.Time.Before(env.Since) {
			continue
		}
		if !limit.IsZero() && e.Time.After(limit) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// CachedEvents parses path through env.Cache when available.
func CachedEvents(env *core.Env, path string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	if env != nil && env.Cache != nil {
		return env.Cache.Events(path, parse)
	}
	return parse()
}

// Logf logs through env.Logf when set.
func Logf(env *core.Env, format string, args ...any) {
	if env != nil && env.Logf != nil {
		env.Logf(format, args...)
	}
}

// Clamp01to100 clamps a percent value into [0,100].
func ClampPct(p float64) float64 {
	if math.IsNaN(p) || p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// PercentLimit builds a percent-only quota window.
func PercentLimit(provider, account, window, label string, used float64, resets *time.Time) core.Limit {
	return core.Limit{
		Provider: provider, AccountKey: account, Window: window, Label: label,
		UsedPercent: core.F64(ClampPct(used)), Unit: "percent", ResetsAt: resets,
	}
}

// AmountLimit builds a used/limit window; UsedPercent is derived when limit > 0.
func AmountLimit(provider, account, window, label string, used, limit float64, unit string, resets *time.Time) core.Limit {
	l := core.Limit{
		Provider: provider, AccountKey: account, Window: window, Label: label,
		Used: core.F64(used), Limit: core.F64(limit), Unit: unit, ResetsAt: resets,
	}
	if limit > 0 {
		l.UsedPercent = core.F64(ClampPct(used / limit * 100))
	}
	return l
}

// BalanceLimit builds a pure-balance window (Used=nil, Limit=remaining), per the shared convention.
func BalanceLimit(provider, account, window, label string, remaining float64, unit string) core.Limit {
	return core.Limit{
		Provider: provider, AccountKey: account, Window: window, Label: label,
		Limit: core.F64(remaining), Unit: unit,
	}
}

// PricingProvider maps a backend id recorded by a multi-backend agent (OpenCode, Kilo, Pi)
// to the Tally provider id the pricing table understands (hosted-route prices such as
// openrouter/… differ from first-party). Falls back to fallback.
func PricingProvider(backend, fallback string) string {
	b := strings.ToLower(strings.TrimSpace(backend))
	switch b {
	case "":
		return fallback
	case "opencode-go":
		return "opencodego"
	case "amazon-bedrock", "bedrock":
		return "bedrock"
	case "google", "google-gemini", "gemini":
		return "gemini"
	case "google-vertex", "vertex", "vertexai":
		return "vertexai"
	case "azure", "azure-openai":
		return "azureopenai"
	case "fireworks-ai", "fireworks":
		return "fireworks"
	case "together", "togetherai":
		return "together"
	case "moonshotai", "moonshot":
		return "moonshot"
	case "x-ai", "xai":
		return "xai"
	case "zai", "z-ai", "zhipuai":
		return "zai"
	}
	return b
}
