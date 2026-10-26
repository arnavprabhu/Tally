package apikit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ParseAny decodes JSON bytes into generic values (numbers as json.Number).
func ParseAny(b []byte) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// Num converts a JSON scalar (number, json.Number, numeric string with optional
// $, ¥, € , commas or %) into a float64. Booleans and non-finite values are rejected.
func Num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case string:
		return ParseMoney(x)
	}
	return 0, false
}

// ParseMoney parses "$1,234.50", "¥12", "12.5%", " 3 " → float.
func ParseMoney(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("$", "", "¥", "", "€", "", "£", "", ",", "", "%", "", "USD", "", "CNY", "").Replace(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// F returns Num(v) or 0.
func F(v any) float64 { f, _ := Num(v); return f }

// I returns Num(v) truncated to int64 (0 when absent).
func I(v any) int64 { f, _ := Num(v); return int64(f) }

// Str returns a trimmed string for string/number values, "" otherwise.
func Str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// Bool interprets bool / "true" / 1 values. ok=false when absent/unknown.
func Bool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case json.Number, float64:
		f, _ := Num(x)
		return f != 0, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "yes", "active":
			return true, true
		case "false", "0", "no", "inactive", "none":
			return false, true
		}
	}
	return false, false
}

// Obj returns v as an object (nil if not one).
func Obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// Arr returns v as an array (nil if not one).
func Arr(v any) []any { a, _ := v.([]any); return a }

// Path walks nested objects by keys.
func Path(v any, keys ...string) any {
	for _, k := range keys {
		m := Obj(v)
		if m == nil {
			return nil
		}
		v = m[k]
	}
	return v
}

// First returns the first present (non-nil) value among keys in m.
func First(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

// FirstNum returns the first numeric value among keys in m.
func FirstNum(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if f, ok := Num(m[k]); ok {
			return f, true
		}
	}
	return 0, false
}

// FirstStr returns the first non-empty string among keys in m.
func FirstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := Str(m[k]); s != "" {
			return s
		}
	}
	return ""
}

// normKey lowercases and strips non-alphanumerics ("used_percent" → "usedpercent").
func normKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FoldGet looks up a key ignoring case/punctuation (keys given normalized, e.g. "usedpercent").
func FoldGet(m map[string]any, normKeys ...string) any {
	if m == nil {
		return nil
	}
	for _, want := range normKeys {
		for _, k := range SortedKeys(m) {
			if normKey(k) == want {
				return m[k]
			}
		}
	}
	return nil
}

// SortedKeys returns m's keys in sorted order.
func SortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// FindKey does a depth-first search (sorted keys) for the first value stored
// under any of keys (exact match) for which accept returns true.
func FindKey(v any, accept func(any) bool, keys ...string) any {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range keys {
			if val, ok := x[k]; ok && val != nil && (accept == nil || accept(val)) {
				return val
			}
		}
		for _, k := range SortedKeys(x) {
			if r := FindKey(x[k], accept, keys...); r != nil {
				return r
			}
		}
	case []any:
		for _, e := range x {
			if r := FindKey(e, accept, keys...); r != nil {
				return r
			}
		}
	}
	return nil
}

// IsObj / IsArr / IsNum are accept funcs for FindKey.
func IsObj(v any) bool { return Obj(v) != nil }
func IsArr(v any) bool { _, ok := v.([]any); return ok }
func IsNum(v any) bool { _, ok := Num(v); return ok }
func IsStr(v any) bool { return Str(v) != "" }

// FindObjWithAny returns the first object (DFS) containing any of keys.
func FindObjWithAny(v any, keys ...string) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range keys {
			if _, ok := x[k]; ok {
				return x
			}
		}
		for _, k := range SortedKeys(x) {
			if r := FindObjWithAny(x[k], keys...); r != nil {
				return r
			}
		}
	case []any:
		for _, e := range x {
			if r := FindObjWithAny(e, keys...); r != nil {
				return r
			}
		}
	}
	return nil
}

// ExpandEmbeddedJSON replaces string values that themselves contain a JSON
// object/array with the decoded value (Alibaba console gateways nest JSON in strings).
func ExpandEmbeddedJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = ExpandEmbeddedJSON(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = ExpandEmbeddedJSON(e)
		}
		return out
	case string:
		t := strings.TrimSpace(x)
		if len(t) >= 2 && ((t[0] == '{' && t[len(t)-1] == '}') || (t[0] == '[' && t[len(t)-1] == ']')) {
			if d, err := ParseAny([]byte(t)); err == nil {
				return ExpandEmbeddedJSON(d)
			}
		}
	}
	return v
}

// JWTClaims decodes a JWT payload without verifying the signature (routing/expiry hints only).
func JWTClaims(token string) map[string]any {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	v, err := ParseAny(data)
	if err != nil {
		return nil
	}
	return Obj(v)
}

/* ───────── money ───────── */

// usdRates are approximate USD per unit of currency, used only to express
// non-USD balances/spend (CNY on DeepSeek/Moonshot China, EUR on Mistral) in the
// dashboard's USD. Documented as approximate in llmapis.md.
var usdRates = map[string]float64{
	"USD": 1,
	"CNY": 0.14,
	"RMB": 0.14,
	"EUR": 1.08,
	"GBP": 1.27,
	"JPY": 0.0067,
	"HKD": 0.128,
	"SGD": 0.74,
}

// ToUSD converts amount in currency to USD. ok=false for unknown currencies.
func ToUSD(amount float64, currency string) (float64, bool) {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if c == "" {
		c = "USD"
	}
	r, ok := usdRates[c]
	if !ok {
		return 0, false
	}
	return amount * r, true
}

// Money formats an amount with its currency for labels, e.g. "¥12.30 CNY".
func Money(amount float64, currency string) string {
	c := strings.ToUpper(strings.TrimSpace(currency))
	sym := map[string]string{"USD": "$", "CNY": "¥", "RMB": "¥", "EUR": "€", "GBP": "£"}[c]
	s := strconv.FormatFloat(amount, 'f', 2, 64)
	if c == "" || c == "USD" {
		return "$" + s
	}
	return sym + s + " " + c
}
