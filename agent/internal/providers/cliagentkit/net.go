package cliagentkit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
	_ "modernc.org/sqlite" // read-only access to CLI state databases
)

/* ───────── HTTP ───────── */

// HTTPError is returned for non-2xx responses. It carries the status only: a
// vendor's error body can echo the presented token/cookie, and these errors end up
// in the agent log.
type HTTPError struct {
	Status int
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d", e.Status) }

// IsAuthError reports a 401/403 response.
func IsAuthError(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && (he.Status == 401 || he.Status == 403)
}

const maxBody = 8 << 20

// Do performs req with a 10s per-call timeout and returns the body for 2xx responses.
func Do(ctx context.Context, client *http.Client, req *http.Request) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	// Request headers carry credentials: never follow a redirect off-host.
	client = safehttp.Client(client)
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req = req.WithContext(cctx)
	resp, err := client.Do(req)
	if err != nil {
		return nil, scrubErr(req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, scrubErr(req.URL.Host, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, &HTTPError{Status: resp.StatusCode}
	}
	return body, nil
}

// scrubErr drops the full URL (query params can carry identifiers) that
// *url.Error embeds, keeping only the host.
func scrubErr(host string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("request to %s: %w", host, ue.Err)
	}
	return err
}

// Request builds an *http.Request with headers. body may be nil, []byte, string or any JSON value.
func Request(method, rawURL string, headers map[string]string, body any) (*http.Request, error) {
	var rd io.Reader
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
		if headers == nil {
			headers = map[string]string{}
		}
		if _, ok := headers["Content-Type"]; !ok {
			headers["Content-Type"] = "application/json"
		}
	}
	req, err := http.NewRequest(method, rawURL, rd)
	if err != nil {
		return nil, err
	}
	if _, ok := headers["Accept"]; !ok {
		req.Header.Set("Accept", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

// FetchJSON does method rawURL and decodes the JSON response into out (when non-nil).
func FetchJSON(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string, body, out any) error {
	req, err := Request(method, rawURL, headers, body)
	if err != nil {
		return err
	}
	data, err := Do(ctx, client, req)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s: %w", hostOf(rawURL), err)
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "response"
	}
	return u.Host
}

/* ───────── JWT ───────── */

// JWTClaims decodes the (unverified) payload of a JWT. Returns nil on failure.
func JWTClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	seg := parts[1]
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

/* ───────── manual cookie / credential input ───────── */

// CookieInput is a user-pasted credential: a bare Cookie header, "Cookie: …", or a cURL capture.
type CookieInput struct {
	Cookie string // "a=b; c=d" (empty when the input was a bare token)
	Token  string // bare token (no '=' / whitespace) when not a cookie header
	Host   string // host found in a cURL capture or Host header, if any
}

// ParseCookieInput normalizes what users paste via `tally keys set <id>`.
func ParseCookieInput(raw string) CookieInput {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	var in CookieInput
	if s == "" {
		return in
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "curl ") || strings.Contains(s, "\n") {
		// cURL capture or raw HTTP request.
		if u := firstURL(s); u != nil {
			in.Host = u.Host
		}
		for _, line := range splitCaptureLines(s) {
			l := strings.TrimSpace(line)
			ll := strings.ToLower(l)
			switch {
			case strings.HasPrefix(ll, "cookie:"):
				in.Cookie = strings.TrimSpace(l[len("cookie:"):])
			case strings.HasPrefix(ll, "host:"):
				in.Host = strings.TrimSpace(l[len("host:"):])
			}
		}
		if in.Cookie == "" {
			in.Cookie = curlFlagValue(s, "-b", "--cookie")
		}
		return in
	}
	if strings.HasPrefix(lower, "cookie:") {
		in.Cookie = strings.TrimSpace(s[len("cookie:"):])
		return in
	}
	if strings.Contains(s, "=") {
		in.Cookie = s
		return in
	}
	in.Token = s
	return in
}

func firstURL(s string) *url.URL {
	for _, f := range strings.Fields(s) {
		f = strings.Trim(f, `'"`)
		if strings.HasPrefix(f, "https://") || strings.HasPrefix(f, "http://") {
			if u, err := url.Parse(f); err == nil {
				return u
			}
		}
	}
	return nil
}

// splitCaptureLines yields header values from -H '...' flags and raw request lines.
func splitCaptureLines(s string) []string {
	var out []string
	out = append(out, strings.Split(s, "\n")...)
	for _, flag := range []string{"-H", "--header"} {
		rest := s
		for {
			i := strings.Index(rest, flag+" ")
			if i < 0 {
				break
			}
			rest = rest[i+len(flag)+1:]
			v, r := quotedArg(rest)
			out = append(out, v)
			rest = r
		}
	}
	return out
}

func curlFlagValue(s string, flags ...string) string {
	for _, flag := range flags {
		if i := strings.Index(s, flag+" "); i >= 0 {
			v, _ := quotedArg(s[i+len(flag)+1:])
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func quotedArg(s string) (string, string) {
	s = strings.TrimLeft(s, " ")
	if s == "" {
		return "", ""
	}
	q := s[0]
	if q == '\'' || q == '"' {
		if j := strings.IndexByte(s[1:], q); j >= 0 {
			return s[1 : 1+j], s[2+j:]
		}
		return s[1:], ""
	}
	if j := strings.IndexAny(s, " \n"); j >= 0 {
		return s[:j], s[j:]
	}
	return s, ""
}

/* ───────── SQLite ───────── */

// OpenReadOnly opens a SQLite database read-only (WAL-aware; never writes).
func OpenReadOnly(path string) (*sql.DB, error) {
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?mode=ro&_pragma=busy_timeout(2000)&_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// HasTable reports whether table exists.
func HasTable(ctx context.Context, db *sql.DB, name string) bool {
	var n int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&n)
	return err == nil && n > 0
}
