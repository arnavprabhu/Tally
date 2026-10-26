// Package gktest has test helpers for gatewaykit-based providers.
package gktest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// Route is one canned response.
type Route struct {
	Status int
	Body   string
	Header map[string]string
}

// Server records requests and serves canned bodies keyed by "METHOD /path" or "/path".
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	Requests []*http.Request
	Bodies   []string
}

// Serve starts a server. Keys: "/path" (any method) or "POST /path". Unknown → 404.
func Serve(t *testing.T, routes map[string]Route) *Server {
	t.Helper()
	s := &Server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		s.mu.Lock()
		s.Requests = append(s.Requests, r.Clone(context.Background()))
		s.Bodies = append(s.Bodies, string(body))
		s.mu.Unlock()
		rt, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			rt, ok = routes[r.URL.Path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		ct := "application/json"
		for k, v := range rt.Header {
			w.Header().Set(k, v)
			if strings.EqualFold(k, "content-type") {
				ct = v
			}
		}
		w.Header().Set("Content-Type", ct)
		st := rt.Status
		if st == 0 {
			st = 200
		}
		w.WriteHeader(st)
		_, _ = w.Write([]byte(rt.Body))
	}))
	t.Cleanup(s.Close)
	return s
}

// JSON is shorthand for a 200 JSON route.
func JSON(body string) Route { return Route{Body: body} }

// Find returns the first recorded request for path.
func (s *Server) Find(path string) *http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.Requests {
		if r.URL.Path == path {
			return r
		}
	}
	return nil
}

// Now is the fixed clock used by tests.
var Now = time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC)

// Env builds a test env with a key and options.
func Env(key string, opts map[string]string) *core.Env {
	e := &core.Env{
		HTTP:    &http.Client{Timeout: 5 * time.Second},
		Now:     Now,
		Since:   Now.AddDate(0, 0, -90),
		Options: opts,
		Logf:    func(string, ...any) {},
	}
	return e.WithAPIKey(key)
}

// Collect runs a provider and fails the test on error.
func Collect(t *testing.T, p core.Provider, env *core.Env) *core.Result {
	t.Helper()
	if !p.Detect(env) {
		t.Fatalf("%s: Detect false", p.Info().ID)
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatalf("%s: Collect: %v", p.Info().ID, err)
	}
	if res == nil {
		t.Fatalf("%s: nil result", p.Info().ID)
	}
	return res
}

// Limit returns the limit with the given window or fails.
func Limit(t *testing.T, res *core.Result, window string) core.Limit {
	t.Helper()
	for _, l := range res.Limits {
		if l.Window == window {
			return l
		}
	}
	var ws []string
	for _, l := range res.Limits {
		ws = append(ws, l.Window)
	}
	t.Fatalf("no limit window %q (have %v)", window, ws)
	return core.Limit{}
}

// Near compares floats.
func Near(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-6
}

// Ptr derefs a float pointer (NaN-free: -1 for nil).
func Ptr(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}
