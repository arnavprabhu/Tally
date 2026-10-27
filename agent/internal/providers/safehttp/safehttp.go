// Package safehttp hardens the HTTP clients providers use to send credentials.
//
// net/http strips Authorization/Cookie/WWW-Authenticate when a redirect leaves the
// original domain, but it forwards every other header — including custom auth
// headers such as x-api-key, X-Secret-Key, api-key or X-Amz-Security-Token. A
// vendor (or anything able to answer for it) could therefore bounce a request to
// a foreign host and harvest the credential. Clients returned here refuse such
// redirects outright.
package safehttp

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultTimeout is used when no client is supplied (SPEC: 10s per call).
const DefaultTimeout = 10 * time.Second

const maxRedirects = 10

// Client returns a shallow copy of hc (or a fresh 10s client when nil) whose
// redirect policy refuses cross-host redirects and https→http downgrades. The
// Transport (connection pool) is shared with hc. Any CheckRedirect already set
// on hc still runs after the guard.
func Client(hc *http.Client) *http.Client {
	if hc == nil {
		return &http.Client{Timeout: DefaultTimeout, CheckRedirect: CheckRedirect}
	}
	c := *hc
	prev := hc.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := CheckRedirect(req, via); err != nil {
			return err
		}
		if prev != nil {
			return prev(req, via)
		}
		return nil
	}
	return &c
}

// NoRedirect returns a shallow copy of hc (or a fresh 10s client when nil) that
// never follows redirects: 3xx responses are returned as-is.
func NoRedirect(hc *http.Client) *http.Client {
	var c http.Client
	if hc != nil {
		c = *hc
	} else {
		c.Timeout = DefaultTimeout
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// ErrRedirect is wrapped by every refused redirect.
var ErrRedirect = errors.New("refusing redirect")

// CheckRedirect is an http.Client.CheckRedirect policy that allows a redirect
// only to the same host (default ports normalized) or a subdomain of it, and
// never from https to http. The error names the target host only (no path or
// query, which may carry identifiers).
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("%w: stopped after %d redirects", ErrRedirect, maxRedirects)
	}
	if len(via) == 0 {
		return nil
	}
	prev := via[len(via)-1].URL
	next := req.URL
	if strings.EqualFold(prev.Scheme, "https") && !strings.EqualFold(next.Scheme, "https") {
		return fmt.Errorf("%w: https downgrade to %s", ErrRedirect, next.Host)
	}
	// Compare against the first request's host: a chain may not wander off it.
	orig := via[0].URL
	if !sameOrSubHost(orig.Scheme, orig.Host, next.Scheme, next.Host) {
		return fmt.Errorf("%w: cross-host redirect to %s", ErrRedirect, next.Hostname())
	}
	return nil
}

// CheckVendorURL validates a user-overridable URL that will receive a credential.
// It passes only https URLs whose host is one of domains (exactly, or a subdomain
// of it), or http/https URLs whose host is exactly a loopback name (127.0.0.1,
// localhost, ::1 — local proxies and tests). The error names the host only.
func CheckVendorURL(raw string, domains ...string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("invalid endpoint URL")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	scheme := strings.ToLower(u.Scheme)
	if IsLoopbackHost(host) && (scheme == "http" || scheme == "https") {
		return nil
	}
	if scheme != "https" {
		return fmt.Errorf("refusing non-https endpoint %s", host)
	}
	for _, d := range domains {
		d = strings.ToLower(d)
		if host == d || strings.HasSuffix(host, "."+d) {
			return nil
		}
	}
	return fmt.Errorf("refusing untrusted endpoint host %s", host)
}

// IsLoopbackHost reports an exact loopback hostname (not a prefix match:
// "localhost.attacker.example" is not loopback).
func IsLoopbackHost(host string) bool {
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func sameOrSubHost(s1, h1, s2, h2 string) bool {
	host1, port1 := splitHost(s1, h1)
	host2, port2 := splitHost(s2, h2)
	if port1 != port2 {
		return false
	}
	if host1 == host2 {
		return true
	}
	// Subdomain of the original host (mirrors net/http's own header-forwarding rule);
	// never for IP literals.
	if net.ParseIP(host1) != nil {
		return false
	}
	return strings.HasSuffix(host2, "."+host1)
}

func splitHost(scheme, hostport string) (string, string) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, ""
	}
	if port == "" {
		switch strings.ToLower(scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	// An http→https upgrade on the default ports is the same origin host.
	if port == "80" || port == "443" {
		port = "default"
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), ".")), port
}

// VendorDomain returns the registrable domain (last two labels) of a built-in default
// endpoint, e.g. "https://ai-gateway.vercel.sh" → "vercel.sh". Only call it on
// compile-time vendor defaults, never on user input.
func VendorDomain(def string) string {
	u, err := url.Parse(def)
	if err != nil {
		return ""
	}
	labels := strings.Split(strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")), ".")
	if len(labels) < 2 {
		return strings.Join(labels, ".")
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

// CheckOverride validates a configured/env override of the vendor default def that
// will receive a credential: it must stay on def's domain (or extra domains) over
// https, or be an exact loopback host (see CheckVendorURL).
func CheckOverride(raw, def string, extra ...string) error {
	domains := extra
	if d := VendorDomain(def); d != "" {
		domains = append([]string{d}, extra...)
	}
	return CheckVendorURL(raw, domains...)
}
