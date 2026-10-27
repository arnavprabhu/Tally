package gatewaykit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

// RequestTimeout bounds every single HTTP call (SPEC: 10s per call).
const RequestTimeout = 10 * time.Second

// maxBody caps response bodies we read (HTML billing pages can be large).
const maxBody = 8 << 20

// Client is a tiny JSON HTTP client with default headers (auth etc.).
type Client struct {
	HTTP    *http.Client
	Name    string            // provider display name for errors
	Headers map[string]string // sent with every request
}

// NewClient returns a client using env.HTTP (or a 10s default client).
func NewClient(env *core.Env, name string, headers map[string]string) *Client {
	hc := (*http.Client)(nil)
	if env != nil {
		hc = env.HTTP
	}
	if hc == nil {
		hc = &http.Client{Timeout: RequestTimeout}
	}
	if headers == nil {
		headers = map[string]string{}
	}
	// Headers carry credentials (x-api-key etc.): never follow a redirect off-host.
	return &Client{HTTP: safehttp.Client(hc), Name: name, Headers: headers}
}

// Bearer is a convenience header map.
func Bearer(key string) map[string]string { return map[string]string{"Authorization": "Bearer " + key} }

// Response is a raw HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// OK reports a 2xx status.
func (r *Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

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
		msg += " (forbidden — key lacks permission)"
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

// Do performs a request. body may be nil, []byte, string or a JSON-marshalable value.
func (c *Client) Do(ctx context.Context, method, url string, body any, headers map[string]string) (*Response, error) {
	var rd io.Reader
	isJSON := false
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(data)
		isJSON = true
	}
	cctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if isJSON {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: request failed: %w", c.Name, scrubErr(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%s: read body: %w", c.Name, err)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: data}, nil
}

// scrubErr strips the URL (which may carry query params) from transport errors.
func scrubErr(err error) error {
	type unwrapper interface{ Unwrap() error }
	if u, ok := err.(unwrapper); ok && u.Unwrap() != nil {
		return u.Unwrap()
	}
	return err
}

// Get performs a GET and returns the raw response (any status).
func (c *Client) Get(ctx context.Context, url string, headers map[string]string) (*Response, error) {
	return c.Do(ctx, http.MethodGet, url, nil, headers)
}

// GetJSON GETs url, requires 2xx and decodes JSON into out.
func (c *Client) GetJSON(ctx context.Context, url string, headers map[string]string, out any) error {
	resp, err := c.Get(ctx, url, headers)
	if err != nil {
		return err
	}
	return c.Decode(resp, out)
}

// PostJSON POSTs body as JSON, requires 2xx and decodes JSON into out.
func (c *Client) PostJSON(ctx context.Context, url string, body any, headers map[string]string, out any) error {
	resp, err := c.Do(ctx, http.MethodPost, url, body, headers)
	if err != nil {
		return err
	}
	return c.Decode(resp, out)
}

// Decode requires a 2xx response and decodes its JSON body into out.
func (c *Client) Decode(resp *Response, out any) error {
	if !resp.OK() {
		return &StatusError{Name: c.Name, Status: resp.Status}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("%s: unrecognized response: %v", c.Name, err)
	}
	return nil
}

/* ───────── JSON helpers ───────── */

// Num is a float64 that unmarshals from a JSON number or a numeric string. Use
// *Num fields to distinguish "absent/null" from 0.
type Num float64

func (n *Num) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == "" {
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		f, err := strconv.ParseFloat(str, 64)
		if err != nil {
			return fmt.Errorf("not a number: %q", str)
		}
		*n = Num(f)
		return nil
	}
	if s == "true" || s == "false" {
		return fmt.Errorf("not a number: %s", s)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*n = Num(f)
	return nil
}

// F returns the value (0 for nil).
func (n *Num) F() float64 {
	if n == nil {
		return 0
	}
	return float64(*n)
}

// I returns the value as int64 (0 for nil).
func (n *Num) I() int64 { return int64(n.F()) }

// Str is a string that also accepts JSON numbers (e.g. numeric ids).
type Str string

func (s *Str) UnmarshalJSON(b []byte) error {
	t := strings.TrimSpace(string(b))
	if t == "null" {
		return nil
	}
	if strings.HasPrefix(t, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = Str(strings.TrimSpace(v))
		return nil
	}
	*s = Str(t)
	return nil
}

func (s Str) String() string { return string(s) }

// FirstNonEmpty returns the first non-blank string.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// TitleCase turns "pro_plan" / "PRO PLAN" into "Pro Plan".
func TitleCase(s string) string {
	s = strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSpace(s))
	parts := strings.Fields(strings.ToLower(s))
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

/* ───────── cookies ───────── */

// CookieValue extracts one cookie's value from a "a=b; c=d" Cookie header.
func CookieValue(header, name string) string {
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// CookieHeader normalizes a pasted cookie value: strips a leading "Cookie:" and newlines.
func CookieHeader(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 7 && strings.EqualFold(raw[:7], "cookie:") {
		raw = strings.TrimSpace(raw[7:])
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(raw, "\n", " ")), " ")
}
