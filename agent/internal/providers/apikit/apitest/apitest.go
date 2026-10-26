// Package apitest provides helpers for unit-testing apikit providers against
// httptest servers without changing the providers' hard-coded production URLs:
// the returned core.Env carries an http.Client whose transport rewrites every
// request (any scheme/host) to the test server, keeping path + query and adding
// an X-Orig-Host header so handlers can tell hosts apart.
package apitest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// Server is an httptest server with a route table keyed by "METHOD /path" or "/path".
type Server struct {
	*httptest.Server
	mu     sync.Mutex
	routes map[string]http.HandlerFunc
	// Requests records every request seen (method, original host, path, headers).
	Requests []Seen
}

// Seen is one recorded request.
type Seen struct {
	Method, Host, Path, Query string
	Header                    http.Header
	Body                      string
}

// NewServer starts a server; routes map "GET /v1/x" or "/v1/x" → handler.
func NewServer(t *testing.T, routes map[string]http.HandlerFunc) *Server {
	t.Helper()
	s := &Server{routes: routes}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		s.mu.Lock()
		s.Requests = append(s.Requests, Seen{Method: r.Method, Host: r.Header.Get("X-Orig-Host"), Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: string(body)})
		h := s.routes[r.Method+" "+r.URL.Path]
		if h == nil {
			h = s.routes[r.URL.Path]
		}
		s.mu.Unlock()
		if h == nil {
			http.Error(w, `{"error":"no route"}`, http.StatusNotFound)
			return
		}
		r.Body = readCloser{strings.NewReader(string(body))}
		h(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

type readCloser struct{ *strings.Reader }

func (readCloser) Close() error { return nil }

// Seen returns recorded requests whose path matches.
func (s *Server) Seen(path string) []Seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Seen
	for _, r := range s.Requests {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// JSON returns a handler that writes body with status 200.
func JSON(body string) http.HandlerFunc {
	return Status(200, body)
}

// Status returns a handler writing body with the given status.
func Status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

// Value marshals v as the JSON response.
func Value(v any) http.HandlerFunc {
	b, _ := json.Marshal(v)
	return JSON(string(b))
}

type rewrite struct {
	target *url.URL
	base   http.RoundTripper
}

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	c.Header.Set("X-Orig-Host", r.URL.Host)
	c.URL.Scheme = rw.target.Scheme
	c.URL.Host = rw.target.Host
	c.Host = rw.target.Host
	return rw.base.RoundTrip(c)
}

// Env returns a core.Env whose HTTP client routes everything to s, with key set.
func (s *Server) Env(key string, opts map[string]string) *core.Env {
	u, _ := url.Parse(s.URL)
	hc := &http.Client{Timeout: 5 * time.Second, Transport: rewrite{target: u, base: http.DefaultTransport}}
	env := &core.Env{
		Home:    "",
		OS:      "darwin",
		HTTP:    hc,
		Since:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Now:     time.Now().UTC(),
		Options: opts,
		Logf:    func(string, ...any) {},
	}
	return env.WithAPIKey(key)
}

// Collect runs p.Collect with a short timeout.
func Collect(t *testing.T, p core.Provider, env *core.Env) *core.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := p.Collect(ctx, env)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	return res
}

// Limit finds a limit by window name.
func Limit(res *core.Result, window string) *core.Limit {
	for i := range res.Limits {
		if res.Limits[i].Window == window {
			return &res.Limits[i]
		}
	}
	return nil
}

// Near reports |a-b| < 1e-6.
func Near(a, b float64) bool {
	d := a - b
	return d < 1e-6 && d > -1e-6
}

// Val dereferences a float pointer (NaN-safe: returns -1 for nil).
func Val(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

// UnsetPrefixes unsets every environment variable starting with one of the
// prefixes, so developer machines' real credentials/overrides never leak into
// tests. Call from TestMain.
func UnsetPrefixes(prefixes ...string) {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				os.Unsetenv(k)
			}
		}
	}
}
