package idekit

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var runtimeGOOS = runtime.GOOS

// Obj returns v as a JSON object (nil when not an object).
func Obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// Arr returns v as a JSON array.
func Arr(v any) []any {
	a, _ := v.([]any)
	return a
}

// Get walks nested objects: Get(m, "a", "b").
func Get(v any, path ...string) any {
	cur := v
	for _, p := range path {
		m := Obj(cur)
		if m == nil {
			return nil
		}
		cur = m[p]
	}
	return cur
}

// Str returns a trimmed string value ("" otherwise).
func Str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// FirstStr returns the first non-empty string among keys of m.
func FirstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := Str(m[k]); s != "" {
			return s
		}
	}
	return ""
}

// Num coerces JSON numbers and numeric strings to float64.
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
		return f, err == nil
	case string:
		s := strings.ReplaceAll(strings.TrimSpace(x), ",", "")
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// NumOr returns Num(v) or def.
func NumOr(v any, def float64) float64 {
	if f, ok := Num(v); ok {
		return f
	}
	return def
}

// FirstNum returns the first numeric value among keys of m.
func FirstNum(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if f, ok := Num(m[k]); ok {
			return f, true
		}
	}
	return 0, false
}

// Bool returns a JSON boolean (false otherwise).
func Bool(v any) bool {
	b, _ := v.(bool)
	return b
}

// UnixTime converts seconds or milliseconds (auto-detected) to a time.
func UnixTime(n float64) time.Time {
	if n <= 0 {
		return time.Time{}
	}
	if n > 1e14 { // microseconds
		return time.UnixMicro(int64(n)).UTC()
	}
	if n > 1e11 { // milliseconds
		return time.UnixMilli(int64(n)).UTC()
	}
	sec, frac := math.Modf(n)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// ParseTime parses ISO-8601 strings, numeric strings and numbers (s/ms).
func ParseTime(v any) time.Time {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}
		}
		for _, l := range timeLayouts {
			if t, err := time.Parse(l, s); err == nil {
				return t.UTC()
			}
		}
		if f, ok := Num(s); ok {
			return UnixTime(f)
		}
	default:
		if f, ok := Num(v); ok {
			return UnixTime(f)
		}
	}
	return time.Time{}
}

// TimeP is ParseTime returning nil for unparseable values.
func TimeP(v any) *time.Time { return TimePtr(ParseTime(v)) }

// JWTClaims decodes (without verifying) the payload of a JWT.
func JWTClaims(token string) (map[string]any, error) {
	token = strings.TrimSpace(token)
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil, errors.New("not a JWT")
	}
	seg := parts[1]
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
	if err != nil {
		data, err = base64.StdEncoding.DecodeString(seg + strings.Repeat("=", (4-len(seg)%4)%4))
		if err != nil {
			return nil, err
		}
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// JWTExpiry returns the exp claim (zero when absent).
func JWTExpiry(token string) time.Time {
	c, err := JWTClaims(token)
	if err != nil {
		return time.Time{}
	}
	if f, ok := Num(c["exp"]); ok {
		return UnixTime(f)
	}
	return time.Time{}
}

// IsJWT reports whether token looks like a decodable JWT.
func IsJWT(token string) bool {
	_, err := JWTClaims(token)
	return err == nil && strings.Count(strings.TrimSpace(token), ".") == 2
}

// DecodeJSONObject unmarshals data into a map.
func DecodeJSONObject(data []byte) (map[string]any, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	m := Obj(v)
	if m == nil {
		return nil, errors.New("expected a JSON object")
	}
	return m, nil
}
