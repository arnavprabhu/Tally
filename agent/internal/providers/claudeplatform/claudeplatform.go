// Package claudeplatform implements the "claudeplatform" provider: actual Anthropic API spend
// and token usage for an organization via the Anthropic Admin API (sk-ant-admin… key).
package claudeplatform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const (
	providerID       = "claudeplatform"
	anthropicVersion = "2023-06-01"
	maxDailyBuckets  = 31 // API maximum `limit` for bucket_width=1d
	maxPages         = 20
	maxLookbackDays  = 90
)

// baseURL is swappable in tests.
var baseURL = "https://api.anthropic.com"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "Claude Platform (Anthropic API)",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"ANTHROPIC_ADMIN_KEY"},
		DefaultOn:   true,
		Description: "Anthropic API organization spend + tokens per model (Admin API)",
		Docs:        "Needs an Admin API key (sk-ant-admin…, Console → Settings → Admin keys): `tally keys set claudeplatform` or ANTHROPIC_ADMIN_KEY",
	}
}

func (provider) Detect(env *core.Env) bool { return strings.TrimSpace(env.APIKey()) != "" }

type dayModel struct {
	day   time.Time
	model string
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := strings.TrimSpace(env.APIKey())
	if key == "" {
		return nil, errors.New("claudeplatform: no Admin API key configured")
	}
	if !strings.HasPrefix(key, "sk-ant-admin") {
		return nil, errors.New("claudeplatform: key is not an Anthropic Admin API key (expected sk-ant-admin…); inference keys cannot read usage/cost reports")
	}
	logf := env.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -(maxLookbackDays - 1))
	if !env.Since.IsZero() {
		s := env.Since.UTC()
		if sd := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC); sd.After(start) {
			start = sd
		}
	}
	end := today.AddDate(0, 0, 1)

	// x-api-key is a custom header net/http would forward across hosts on redirect.
	c := &client{http: safehttp.Client(env.HTTP), key: key}
	res := &core.Result{Replace: true}

	// Organization (account). Non-fatal.
	acct := core.Account{Provider: providerID, BillingMode: core.BillingAPI}
	var org struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.get(ctx, "/v1/organizations/me", nil, &org); err != nil {
		logf("claudeplatform: organization lookup failed: %v", err)
	} else {
		acct.AccountKey = core.AccountKey(org.ID)
		acct.Label = strings.TrimSpace(org.Name)
	}
	res.Accounts = append(res.Accounts, acct)

	agg := map[dayModel]*core.UsageEvent{}
	get := func(day time.Time, model string) *core.UsageEvent {
		k := dayModel{day, model}
		if e, ok := agg[k]; ok {
			return e
		}
		e := &core.UsageEvent{Provider: providerID, AccountKey: acct.AccountKey, Model: model, Time: day, Source: core.SourceBillingAPI}
		agg[k] = e
		return e
	}

	var errs []error
	// Token usage per model per day.
	msgQ := url.Values{"group_by[]": {"model"}}
	err := c.paged(ctx, "/v1/organizations/usage_report/messages", start, end, msgQ, func(raw json.RawMessage) error {
		var b struct {
			StartingAt string `json:"starting_at"`
			Results    []struct {
				Uncached      int64 `json:"uncached_input_tokens"`
				CacheRead     int64 `json:"cache_read_input_tokens"`
				Output        int64 `json:"output_tokens"`
				CacheCreation *struct {
					E1h int64 `json:"ephemeral_1h_input_tokens"`
					E5m int64 `json:"ephemeral_5m_input_tokens"`
				} `json:"cache_creation"`
				Model *string `json:"model"`
			} `json:"results"`
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		day, ok := parseDay(b.StartingAt)
		if !ok {
			return nil
		}
		for _, r := range b.Results {
			e := get(day, modelName(r.Model, nil, nil))
			e.Tokens.Input += max(0, r.Uncached)
			e.Tokens.Output += max(0, r.Output)
			e.Tokens.CacheRead += max(0, r.CacheRead)
			if r.CacheCreation != nil {
				e.Tokens.CacheWrite += max(0, r.CacheCreation.E1h) + max(0, r.CacheCreation.E5m)
			}
		}
		return nil
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("claudeplatform: usage_report/messages: %w", err))
	}

	// Billed cost per day (grouped by description → carries the model for token costs).
	costQ := url.Values{"group_by[]": {"description"}}
	err = c.paged(ctx, "/v1/organizations/cost_report", start, end, costQ, func(raw json.RawMessage) error {
		var b struct {
			StartingAt string `json:"starting_at"`
			Results    []struct {
				Amount      json.RawMessage `json:"amount"`
				Currency    string          `json:"currency"`
				Model       *string         `json:"model"`
				Description *string         `json:"description"`
				CostType    *string         `json:"cost_type"`
			} `json:"results"`
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		day, ok := parseDay(b.StartingAt)
		if !ok {
			return nil
		}
		for _, r := range b.Results {
			e := get(day, modelName(r.Model, r.Description, r.CostType))
			e.CostUSD += centsToUSD(r.Amount)
		}
		return nil
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("claudeplatform: cost_report: %w", err))
	}

	// With Replace=true events are absolute totals; only emit when both reports succeeded so a
	// failed cost call can't zero out previously uploaded spend.
	if len(errs) == 0 {
		keys := make([]dayModel, 0, len(agg))
		for k := range agg {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if !keys[i].day.Equal(keys[j].day) {
				return keys[i].day.Before(keys[j].day)
			}
			return keys[i].model < keys[j].model
		})
		for _, k := range keys {
			e := agg[k]
			if e.Time.After(now) || (e.Tokens.Total() == 0 && e.CostUSD == 0) {
				continue
			}
			res.Events = append(res.Events, *e)
		}
	}
	return res, errors.Join(errs...)
}

type client struct {
	http *http.Client
	key  string
}

func (c *client) get(ctx context.Context, path string, q url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := baseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", c.key)
	req.Header.Set("anthropic-version", anthropicVersion)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return ue.Err
		}
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("HTTP %d (Admin API key rejected or lacks permission)", resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("HTTP 429 (rate limited, retry-after %q)", resp.Header.Get("Retry-After"))
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("invalid JSON response")
	}
	return nil
}

// paged walks a report endpoint (bucket_width=1d) following has_more/next_page.
func (c *client) paged(ctx context.Context, path string, start, end time.Time, extra url.Values, onBucket func(json.RawMessage) error) error {
	page := ""
	for i := 0; i < maxPages; i++ {
		q := url.Values{
			"starting_at":  {start.Format(time.RFC3339)},
			"ending_at":    {end.Format(time.RFC3339)},
			"bucket_width": {"1d"},
			"limit":        {strconv.Itoa(maxDailyBuckets)},
		}
		for k, v := range extra {
			q[k] = v
		}
		if page != "" {
			q.Set("page", page)
		}
		var resp struct {
			Data     []json.RawMessage `json:"data"`
			HasMore  bool              `json:"has_more"`
			NextPage *string           `json:"next_page"`
		}
		if err := c.get(ctx, path, q, &resp); err != nil {
			return err
		}
		for _, b := range resp.Data {
			if err := onBucket(b); err != nil {
				return errors.New("invalid bucket in response")
			}
		}
		if !resp.HasMore || resp.NextPage == nil || *resp.NextPage == "" {
			return nil
		}
		page = *resp.NextPage
	}
	return errors.New("too many pages")
}

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, false
	}
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
}

// centsToUSD: the cost report `amount` is a decimal string in the lowest currency unit (cents).
func centsToUSD(raw json.RawMessage) float64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v / 100
}

func modelName(model, description, costType *string) string {
	for _, p := range []*string{model, description, costType} {
		if p != nil && strings.TrimSpace(*p) != "" {
			if p == model {
				return normalizeModel(*p)
			}
			return strings.TrimSpace(*p)
		}
	}
	return "other"
}

var (
	reBedrockVersion = regexp.MustCompile(`-v\d+:\d+$`)
	reDateSuffix     = regexp.MustCompile(`-\d{8}$`)
)

// normalizeModel matches claude.NormalizeModel so API and Claude Code rows group together.
func normalizeModel(raw string) string {
	m := strings.TrimSpace(raw)
	m = strings.TrimPrefix(m, "anthropic.")
	if strings.Contains(m, "claude-") {
		if i := strings.LastIndex(m, "."); i >= 0 && strings.HasPrefix(m[i+1:], "claude-") {
			m = m[i+1:]
		}
	}
	m = reBedrockVersion.ReplaceAllString(m, "")
	if i := strings.Index(m, "@"); i > 0 && strings.HasPrefix(m, "claude-") {
		m = m[:i]
	}
	if strings.HasPrefix(m, "claude-") {
		m = reDateSuffix.ReplaceAllString(m, "")
	}
	return m
}
