package apikit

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
const RequestTimeout = 10 * time.Second

// maxBody caps response bodies we read (HTML billing pages can be large).
const maxBody = 8 << 20

// BrowserUA is a desktop browser User-Agent for console/cookie endpoints that
// reject non-browser clients (mirrors CodexBar).
const BrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

// Client is a small HTTP client with default headers (auth etc.).
type Client struct {
	HTTP    *http.Client
	Name    string            // provider display name for errors
	Headers map[string]string // sent with every request
}

// NewClient returns a client using env.HTTP (or a 10s default client).
func NewClient(env *core.Env, name string, headers map[string]string) *Client {
	var hc *http.Client
	if env != nil {
		hc = env.HTTP
	}
	if hc == nil {
		hc = &http.Client{Timeout: RequestTimeout}
	}
	if headers == nil {
		headers = map[string]string{}
	}
	// Headers carry credentials (x-api-key, Cookie…): never follow a redirect off-host.
	return &Client{HTTP: safehttp.Client(hc), Name: name, Headers: headers}
}

// Bearer returns an Authorization header map.
func Bearer(key string) map[string]string { return map[string]string{"Authorization": "Bearer " + key} }

// Response is a raw HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	URL    *url.URL // final URL after redirects
}

// OK reports a 2xx status.
func (r *Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

// JSON decodes the body into v.
func (r *Response) JSON(v any) error { return json.Unmarshal(r.Body, v) }

// Any decodes the body as generic JSON.
func (r *Response) Any() (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(r.Body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// StatusError is returned for non-2xx responses. It never includes secrets.
type StatusError struct {
	Name   string
	Status int
	Hint   string
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("%s: HTTP %d", e.Name, e.Status)
	switch {
	case e.Status == 401:
		msg += " (unauthorized — check the key/cookie)"
	case e.Status == 403:
		msg += " (forbidden — credential lacks permission)"
	case e.Status == 404:
		msg += " (not found)"
	case e.Status == 429:
		msg += " (rate limited)"
	case e.Status >= 500:
		msg += " (provider unavailable)"
	}
	if e.Hint != "" {
		msg += ": " + e.Hint
	}
	return msg
}

// IsStatus reports whether err is a StatusError with one of the given codes.
func IsStatus(err error, codes ...int) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	for _, c := range codes {
		if se.Status == c {
			return true
		}
	}
	return false
}

// Request describes one HTTP call.
type Request struct {
	Method  string
	URL     string
	Body    any // nil, []byte, string, url.Values (form) or a JSON-marshalable value
	Headers map[string]string
	// NoRedirect returns 3xx responses as-is instead of following them.
	NoRedirect bool
}

// Do performs a request and returns the raw response (any status).
func (c *Client) Do(ctx context.Context, rq Request) (*Response, error) {
	var rd io.Reader
	ctype := ""
	switch b := rq.Body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	case url.Values:
		rd = strings.NewReader(b.Encode())
		ctype = "application/x-www-form-urlencoded"
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(data)
		ctype = "application/json"
	}
	method := rq.Method
	if method == "" {
		method = http.MethodGet
	}
	cctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, method, rq.URL, rd)
	if err != nil {
		return nil, fmt.Errorf("%s: bad request URL", c.Name)
	}
	req.Header.Set("Accept", "application/json")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range rq.Headers {
		req.Header.Set(k, v)
	}
	hc := safehttp.Client(c.HTTP)
	if rq.NoRedirect {
		hc = safehttp.NoRedirect(c.HTTP)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: request failed: %w", c.Name, scrubErr(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%s: reading response: %w", c.Name, scrubErr(err))
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body, URL: resp.Request.URL}, nil
}

// Get performs a GET and returns the response if 2xx, else a *StatusError.
func (c *Client) Get(ctx context.Context, u string, headers map[string]string) (*Response, error) {
	return c.Check(c.Do(ctx, Request{URL: u, Headers: headers}))
}

// Post performs a POST and returns the response if 2xx, else a *StatusError.
func (c *Client) Post(ctx context.Context, u string, body any, headers map[string]string) (*Response, error) {
	return c.Check(c.Do(ctx, Request{Method: http.MethodPost, URL: u, Body: body, Headers: headers}))
}

// GetJSON GETs u and decodes a 2xx JSON body into v.
func (c *Client) GetJSON(ctx context.Context, u string, headers map[string]string, v any) error {
	resp, err := c.Get(ctx, u, headers)
	if err != nil {
		return err
	}
	if err := resp.JSON(v); err != nil {
		return fmt.Errorf("%s: invalid JSON response", c.Name)
	}
	return nil
}

// PostJSON POSTs body and decodes a 2xx JSON body into v.
func (c *Client) PostJSON(ctx context.Context, u string, body any, headers map[string]string, v any) error {
	resp, err := c.Post(ctx, u, body, headers)
	if err != nil {
		return err
	}
	if err := resp.JSON(v); err != nil {
		return fmt.Errorf("%s: invalid JSON response", c.Name)
	}
	return nil
}

// Check converts a non-2xx response into a *StatusError.
func (c *Client) Check(resp *Response, err error) (*Response, error) {
	if err != nil {
		return nil, err
	}
	if !resp.OK() {
		return resp, &StatusError{Name: c.Name, Status: resp.Status}
	}
	return resp, nil
}

// scrubErr removes URLs (which could carry query parameters) from transport errors.
func scrubErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, context.DeadlineExceeded) || ue.Timeout() {
			return errors.New("timeout")
		}
		return errors.New(ue.Err.Error())
	}
	return err
}
