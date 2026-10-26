package apikit

import (
	"regexp"
	"strings"
)

// NormalizeCookie accepts a raw `Cookie:` header, a bare "a=b; c=d" list or a
// whole "Copy as cURL" command and returns "a=b; c=d" ("" when nothing usable).
func NormalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "curl ") || strings.Contains(s, " -H ") || strings.Contains(s, " -b ") {
		if m := curlCookieRe.FindStringSubmatch(s); m != nil {
			s = m[1]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) > 7 && strings.EqualFold(s[:7], "cookie:") {
		s = strings.TrimSpace(s[7:])
	}
	var parts []string
	for _, p := range strings.Split(s, ";") {
		p = strings.TrimSpace(p)
		if i := strings.Index(p, "="); i > 0 {
			parts = append(parts, strings.TrimSpace(p[:i])+"="+strings.TrimSpace(p[i+1:]))
		}
	}
	return strings.Join(parts, "; ")
}

var curlCookieRe = regexp.MustCompile(`(?i)(?:-H\s+['"]cookie:\s*|-b\s+['"]|--cookie\s+['"])([^'"]*)['"]`)

// CookieValue returns the value of cookie name (case-insensitive) in header.
func CookieValue(header, name string) string {
	for _, p := range strings.Split(header, ";") {
		p = strings.TrimSpace(p)
		if i := strings.Index(p, "="); i > 0 && strings.EqualFold(strings.TrimSpace(p[:i]), name) {
			return strings.TrimSpace(p[i+1:])
		}
	}
	return ""
}

// CookieNames returns the cookie names present in header.
func CookieNames(header string) []string {
	var out []string
	for _, p := range strings.Split(header, ";") {
		p = strings.TrimSpace(p)
		if i := strings.Index(p, "="); i > 0 {
			out = append(out, strings.TrimSpace(p[:i]))
		}
	}
	return out
}

// BalanceMoney adds a remaining-balance limit converted to USD. When the
// currency is not USD the native amount is kept in the label.
func (r *Result) BalanceMoney(window, label string, amount float64, currency string) {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if c == "" || c == "USD" {
		r.Balance(window, label, amount, "usd")
		return
	}
	if usd, ok := ToUSD(amount, c); ok {
		r.Balance(window, label+" ("+Money(amount, c)+")", usd, "usd")
		return
	}
	r.Balance(window, label+" ("+Money(amount, c)+")", amount, "credits")
}
