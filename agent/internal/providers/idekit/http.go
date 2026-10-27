package idekit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

// RequestTimeout bounds every single HTTP call (SPEC: 10s per call).
var RequestTimeout = 10 * time.Second

const maxBody = 16 << 20

// BrowserUA is a desktop Chrome UA used by endpoints that reject non-browser clients.
const BrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

// HTTPError is a non-2xx response. It never carries the response body (privacy).
type HTTPError struct {
	Status int
	URL    string // scheme+host+path only
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d from %s", e.Status, e.URL) }

// Unauthorized reports a 401/403.
func (e *HTTPError) Unauthorized() bool { return e.Status == 401 || e.Status == 403 }

// IsUnauthorized reports whether err is an HTTP 401/403.
func IsUnauthorized(err error) bool {
	he, ok := err.(*HTTPError)
	return ok && he.Unauthorized()
}

// Request describes one HTTP call.
type Request struct {
	Method string
	URL    string
	Header map[string]string
	// Body: nil, []byte, string, or any JSON-marshalable value.
	Body any
	// NoRedirect returns 3xx responses instead of following them.
	NoRedirect bool
}

// Response is a raw response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	URL    string // final URL after redirects
}

func client(env *core.Env, noRedirect bool) *http.Client {
	var hc *http.Client
	if env != nil && env.HTTP != nil {
		hc = env.HTTP
	} else {
		hc = &http.Client{Timeout: RequestTimeout}
	}
	if noRedirect {
		return safehttp.NoRedirect(hc)
	}
	// Request headers carry credentials: never follow a redirect off-host.
	return safehttp.Client(hc)
}

func safeURL(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

// Do performs a request and returns the raw response (any status).
func Do(ctx context.Context, env *core.Env, r Request) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	var body io.Reader
	isJSON := false
	switch b := r.Body.(type) {
	case nil:
	case []byte:
		body = bytes.NewReader(b)
	case string:
		body = strings.NewReader(b)
	default:
		buf, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(buf)
		isJSON = true
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL, body)
	if err != nil {
		return nil, err
	}
	if isJSON {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Header {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := client(env, r.NoRedirect).Do(req)
	if err != nil {
		// Unwrap *url.Error: its message re-inserts the raw URL incl. query params.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("request to %s failed: %w", safeURL(r.URL), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	final := r.URL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: data, URL: final}, nil
}

// DoOK performs a request and returns *HTTPError for non-2xx statuses.
func DoOK(ctx context.Context, env *core.Env, r Request) (*Response, error) {
	resp, err := Do(ctx, env, r)
	if err != nil {
		return nil, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return resp, &HTTPError{Status: resp.Status, URL: safeURL(r.URL)}
	}
	return resp, nil
}

// JSON performs a request expecting a 2xx JSON response decoded into out
// (out may be *map[string]any, *any or a struct pointer).
func JSON(ctx context.Context, env *core.Env, r Request, out any) error {
	if r.Header == nil {
		r.Header = map[string]string{}
	}
	if _, ok := r.Header["Accept"]; !ok {
		r.Header["Accept"] = "application/json"
	}
	resp, err := DoOK(ctx, env, r)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("invalid JSON from %s: %w", safeURL(r.URL), err)
	}
	return nil
}

// Bearer returns "Bearer <tok>" (idempotent).
func Bearer(tok string) string {
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(strings.ToLower(tok), "bearer ") {
		return "Bearer " + strings.TrimSpace(tok[7:])
	}
	return "Bearer " + tok
}
