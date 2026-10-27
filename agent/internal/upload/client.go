// Package upload is the agent ⇄ server HTTP client (SPEC "HTTP API"):
// device login, ingest (chunked, retried) and agent config.
package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
)

// Limits per ingest request (SPEC).
const (
	MaxUsagePerRequest  = 5000
	MaxLimitsPerRequest = 500
)

// Device describes this machine.
type Device struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
}

// UsageRow is one hourly bucket on the wire.
type UsageRow struct {
	Provider         string  `json:"provider"`
	AccountKey       string  `json:"account_key"`
	Model            string  `json:"model"`
	Project          string  `json:"project"`
	Hour             string  `json:"hour"`
	Source           string  `json:"source"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	Requests         int64   `json:"requests"`
	CostUSD          float64 `json:"cost_usd"`
}

// LimitRow is one limit snapshot on the wire.
type LimitRow struct {
	Provider    string   `json:"provider"`
	AccountKey  string   `json:"account_key"`
	Window      string   `json:"window"`
	Label       string   `json:"label"`
	UsedPercent *float64 `json:"used_percent"`
	Used        *float64 `json:"used"`
	Limit       *float64 `json:"limit"`
	Unit        string   `json:"unit"`
	ResetsAt    *string  `json:"resets_at"`
}

// LimitFromCore converts a core.Limit to its wire form.
func LimitFromCore(l core.Limit) LimitRow {
	r := LimitRow{
		Provider: l.Provider, AccountKey: l.AccountKey, Window: l.Window, Label: l.Label,
		UsedPercent: l.UsedPercent, Used: l.Used, Limit: l.Limit, Unit: l.Unit,
	}
	if l.ResetsAt != nil && !l.ResetsAt.IsZero() {
		s := l.ResetsAt.UTC().Format(time.RFC3339)
		r.ResetsAt = &s
	}
	return r
}

// Payload is the POST /api/ingest body.
type Payload struct {
	AgentVersion string         `json:"agent_version"`
	Device       Device         `json:"device"`
	Accounts     []core.Account `json:"accounts"`
	Usage        []UsageRow     `json:"usage"`
	Limits       []LimitRow     `json:"limits"`
}

// Normalize replaces nil slices with empty ones so they marshal as [].
func (p *Payload) Normalize() {
	if p.Accounts == nil {
		p.Accounts = []core.Account{}
	}
	if p.Usage == nil {
		p.Usage = []UsageRow{}
	}
	if p.Limits == nil {
		p.Limits = []LimitRow{}
	}
}

// Chunk splits a payload into requests of at most maxUsage usage rows and maxLimits
// limits. Accounts are repeated in every chunk. Always returns at least one chunk.
func Chunk(p Payload, maxUsage, maxLimits int) []Payload {
	if maxUsage <= 0 {
		maxUsage = MaxUsagePerRequest
	}
	if maxLimits <= 0 {
		maxLimits = MaxLimitsPerRequest
	}
	var out []Payload
	u, l := p.Usage, p.Limits
	for first := true; first || len(u) > 0 || len(l) > 0; first = false {
		c := Payload{AgentVersion: p.AgentVersion, Device: p.Device, Accounts: p.Accounts}
		nu := min(len(u), maxUsage)
		nl := min(len(l), maxLimits)
		c.Usage, u = u[:nu:nu], u[nu:]
		c.Limits, l = l[:nl:nl], l[nl:]
		c.Normalize()
		out = append(out, c)
	}
	return out
}

// IngestResponse is the server reply.
type IngestResponse struct {
	OK       bool `json:"ok"`
	Accepted struct {
		Usage  int `json:"usage"`
		Limits int `json:"limits"`
	} `json:"accepted"`
	ServerTime string `json:"server_time"`
}

// DeviceStart is the POST /api/device/start reply.
type DeviceStart struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// PollResult is the successful POST /api/device/poll reply.
type PollResult struct {
	Token    string `json:"token"`
	DeviceID string `json:"device_id"`
	User     struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"user"`
}

// AgentConfig is GET /api/agent/config.
type AgentConfig struct {
	SyncIntervalSeconds int    `json:"sync_interval_seconds"`
	MinAgentVersion     string `json:"min_agent_version"`
	PricingVersion      string `json:"pricing_version"`
}

// Errors.
var (
	ErrPending      = errors.New("authorization_pending")
	ErrSlowDown     = errors.New("slow_down")
	ErrDenied       = errors.New("access_denied")
	ErrExpired      = errors.New("expired_token")
	ErrUnauthorized = errors.New("device token rejected by server — run `tally login` again")
)

// APIError is a non-2xx reply.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("server returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("server returned HTTP %d: %s", e.Status, e.Message)
}

// Client talks to the Tally server.
type Client struct {
	Server    string
	Token     string
	UserAgent string
	HTTP      *http.Client
	// Retries for ingest (attempts = Retries+1). Backoff starts at BaseBackoff.
	Retries     int
	BaseBackoff time.Duration
	Sleep       func(ctx context.Context, d time.Duration) error
}

// New builds a client with sane defaults.
func New(server, token, userAgent string) *Client {
	return &Client{
		Server: strings.TrimRight(server, "/"), Token: token, UserAgent: userAgent,
		HTTP:    &http.Client{Timeout: 60 * time.Second, CheckRedirect: SameOriginRedirect},
		Retries: 4, BaseBackoff: time.Second,
	}
}

// SameOriginRedirect is an http.Client CheckRedirect that only follows redirects to
// the same scheme and host as the original request, so the device token (and the
// update channel) can't be bounced to another host or downgraded to plain http.
func SameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	first := via[0].URL
	if req.URL.Scheme != first.Scheme || !strings.EqualFold(req.URL.Host, first.Host) {
		return fmt.Errorf("refusing redirect from %s://%s to %s://%s", first.Scheme, first.Host, req.URL.Scheme, req.URL.Host)
	}
	return nil
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends one request and decodes a JSON reply into out (if non-nil).
// Returns the status code, Retry-After (if any) and an error for non-2xx.
func (c *Client) do(ctx context.Context, method, path string, body any, auth bool, out any) (int, time.Duration, error) {
	if err := config.CheckServerURL(c.Server); err != nil {
		return 0, 0, err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Server+path, rd)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var ra time.Duration
	if s := resp.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			ra = time.Duration(n) * time.Second
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" && len(data) > 0 && len(data) < 200 && !bytes.Contains(data, []byte("<")) {
			e.Error = strings.TrimSpace(string(data))
		}
		return resp.StatusCode, ra, &APIError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, ra, fmt.Errorf("decode %s reply: %w", path, err)
		}
	}
	return resp.StatusCode, ra, nil
}

// StartDevice begins the device-code login.
func (c *Client) StartDevice(ctx context.Context, clientName, version string, d Device) (*DeviceStart, error) {
	body := map[string]string{
		"client_name": clientName, "hostname": d.Hostname, "os": d.OS, "arch": d.Arch, "agent_version": version,
	}
	var out DeviceStart
	if _, _, err := c.do(ctx, http.MethodPost, "/api/device/start", body, false, &out); err != nil {
		return nil, err
	}
	if out.DeviceCode == "" || out.UserCode == "" {
		return nil, errors.New("server returned an incomplete device code")
	}
	if out.Interval <= 0 {
		out.Interval = 3
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 900
	}
	return &out, nil
}

// PollDevice polls once. Returns ErrPending / ErrSlowDown / ErrDenied / ErrExpired.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (*PollResult, error) {
	var out PollResult
	status, _, err := c.do(ctx, http.MethodPost, "/api/device/poll", map[string]string{"device_code": deviceCode}, false, &out)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) {
			switch {
			case ae.Message == "authorization_pending" || status == 428:
				return nil, ErrPending
			case ae.Message == "slow_down" || status == 429:
				return nil, ErrSlowDown
			case ae.Message == "access_denied" || status == 403:
				return nil, ErrDenied
			case ae.Message == "expired_token" || status == 410:
				return nil, ErrExpired
			}
		}
		return nil, err
	}
	if out.Token == "" {
		return nil, errors.New("server returned no token")
	}
	return &out, nil
}

// WaitForToken polls until approved, denied or expired.
func (c *Client) WaitForToken(ctx context.Context, ds *DeviceStart) (*PollResult, error) {
	interval := time.Duration(ds.Interval) * time.Second
	deadline := time.Now().Add(time.Duration(ds.ExpiresIn) * time.Second)
	netErrors := 0
	for {
		if err := c.sleep(ctx, interval); err != nil {
			return nil, err
		}
		res, err := c.PollDevice(ctx, ds.DeviceCode)
		switch {
		case err == nil:
			return res, nil
		case errors.Is(err, ErrPending):
			netErrors = 0
		case errors.Is(err, ErrSlowDown):
			interval += 5 * time.Second
		case errors.Is(err, ErrDenied), errors.Is(err, ErrExpired):
			return nil, err
		default:
			var ae *APIError
			if errors.As(err, &ae) && ae.Status < 500 {
				return nil, err
			}
			netErrors++
			if netErrors > 10 {
				return nil, err
			}
		}
		if time.Now().After(deadline) {
			return nil, ErrExpired
		}
	}
}

// Ingest uploads one payload chunk with retries. 401 → ErrUnauthorized.
func (c *Client) Ingest(ctx context.Context, p Payload) (*IngestResponse, error) {
	p.Normalize()
	backoff := c.BaseBackoff
	if backoff <= 0 {
		backoff = time.Second
	}
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			d := backoff + time.Duration(rand.Int64N(int64(backoff)/2+1))
			if err := c.sleep(ctx, d); err != nil {
				return nil, err
			}
			backoff *= 2
		}
		var out IngestResponse
		status, ra, err := c.do(ctx, http.MethodPost, "/api/ingest", p, true, &out)
		if err == nil {
			return &out, nil
		}
		lastErr = err
		if status == http.StatusUnauthorized {
			return nil, ErrUnauthorized
		}
		if status != 0 && status != 429 && status < 500 {
			return nil, err // client error: retrying won't help
		}
		if ra > 0 && ra < 5*time.Minute {
			backoff = ra
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

// FetchAgentConfig reads GET /api/agent/config.
func (c *Client) FetchAgentConfig(ctx context.Context) (*AgentConfig, error) {
	var out AgentConfig
	status, _, err := c.do(ctx, http.MethodGet, "/api/agent/config", nil, true, &out)
	if status == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RevokeSelf asks the server to revoke this device's token (POST /api/device/revoke),
// so a logged-out machine's token stops working even if it was copied.
func (c *Client) RevokeSelf(ctx context.Context) error {
	status, _, err := c.do(ctx, http.MethodPost, "/api/device/revoke", nil, true, nil)
	if status == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	return err
}
