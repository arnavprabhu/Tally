package idekit

import (
	"strings"
)

// Credential normalisation for values the user pastes via `tally keys set <id>`.
// Accepted shapes (mirrors CodexBar's manual cookie option):
//   - a bare token value                     → "<defaultName>=<value>" when defaultName != ""
//   - a Cookie header value "a=1; b=2"        → as-is
//   - "Cookie: a=1; b=2"                     → header value
//   - a full "Copy as cURL" command          → its -H 'Cookie: …' / -b '…' value

// CurlHeaders parses a "Copy as cURL" capture into a header map (lowercased names).
// Returns nil when raw is not a curl command.
func CurlHeaders(raw string) map[string]string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(s), "curl ") {
		return nil
	}
	args := shellSplit(s)
	out := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "-H" || a == "--header") && i+1 < len(args):
			i++
			if k, v, ok := strings.Cut(args[i], ":"); ok {
				out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		case (a == "-b" || a == "--cookie") && i+1 < len(args):
			i++
			out["cookie"] = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://"):
			out[":url"] = a
		}
	}
	return out
}

// shellSplit splits a POSIX-ish command line honouring single/double quotes and
// backslash line continuations (enough for browser "Copy as cURL" output).
func shellSplit(s string) []string {
	var out []string
	var cur strings.Builder
	inS, inD, has := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inS:
			if c == '\'' {
				inS = false
			} else {
				cur.WriteByte(c)
			}
		case inD:
			if c == '"' {
				inD = false
			} else if c == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\' || s[i+1] == '$') {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
		case c == '\'':
			inS, has = true, true
		case c == '"':
			inD, has = true, true
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			// $'…' ANSI-C quoting (Chrome on macOS) — treat like single quotes.
			i++
			inS, has = true, true
		case c == '\\' && i+1 < len(s) && (s[i+1] == '\n' || s[i+1] == '\r'):
			i++
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			has = true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// CookieHeader normalises a pasted credential into a Cookie header value.
func CookieHeader(raw, defaultName string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if h := CurlHeaders(s); h != nil {
		return h["cookie"]
	}
	if len(s) >= 7 && strings.EqualFold(s[:7], "cookie:") {
		s = strings.TrimSpace(s[7:])
	}
	if !strings.Contains(s, "=") && defaultName != "" {
		return defaultName + "=" + s
	}
	return s
}

// CookieValue returns the value of a cookie in a header ("" when absent).
func CookieValue(header, name string) string {
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// FilterCookies keeps only the named cookies.
func FilterCookies(header string, names ...string) string {
	keep := map[string]bool{}
	for _, n := range names {
		keep[n] = true
	}
	var parts []string
	for _, part := range strings.Split(header, ";") {
		p := strings.TrimSpace(part)
		k, _, ok := strings.Cut(p, "=")
		if ok && keep[strings.TrimSpace(k)] {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "; ")
}

// BearerToken extracts a bare token from "Authorization: Bearer x", "Bearer x",
// a cURL capture's Authorization header, or a bare token.
func BearerToken(raw string) string {
	s := strings.TrimSpace(raw)
	if h := CurlHeaders(s); h != nil {
		s = h["authorization"]
	}
	if len(s) >= 14 && strings.EqualFold(s[:14], "authorization:") {
		s = strings.TrimSpace(s[14:])
	}
	if len(s) >= 7 && strings.EqualFold(s[:7], "bearer ") {
		s = strings.TrimSpace(s[7:])
	}
	return s
}

// LooksLikeCookie reports whether a pasted value is a cookie header / cURL capture
// rather than a bare token.
func LooksLikeCookie(raw string) bool {
	s := strings.TrimSpace(raw)
	if h := CurlHeaders(s); h != nil {
		return h["cookie"] != ""
	}
	if len(s) >= 7 && strings.EqualFold(s[:7], "cookie:") {
		return true
	}
	return strings.Contains(s, "=") && !strings.HasPrefix(strings.ToLower(s), "bearer ")
}
