// Package openai collects OpenAI API Platform organization usage with an Admin API key
// (OPENAI_ADMIN_KEY): daily billed cost from /v1/organization/costs (SourceBillingAPI) and daily
// per-model token usage from /v1/organization/usage/completions (SourceProviderAPI). Port of
// CodexBar's openai.js plugin.
package openai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const providerID = "openai"

var baseURL = "https://api.openai.com"

func init() { core.Register(&Provider{}) }

// Provider implements core.Provider for the OpenAI Admin usage/costs API.
type Provider struct {
	mu    sync.Mutex
	cache map[string]cached // by key hash; daemon-lifetime throttle
}

type cached struct {
	at  time.Time
	res *core.Result
}

func (p *Provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "OpenAI API",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"OPENAI_ADMIN_KEY"},
		DefaultOn:   true,
		Description: "OpenAI API Platform: daily billed cost + per-model tokens (organization Admin key)",
		Docs:        "tally keys set openai (an sk-admin-… key; env OPENAI_ADMIN_KEY). Options: project_id, org_name, org_id, lookback_days, min_interval_minutes",
	}
}

func (p *Provider) Detect(env *core.Env) bool { return strings.TrimSpace(env.APIKey()) != "" }

func opt(env *core.Env, k string) string {
	if env.Options == nil {
		return ""
	}
	return strings.TrimSpace(env.Options[k])
}

func optInt(env *core.Env, k string, def int) int {
	if v, err := strconv.Atoi(opt(env, k)); err == nil && v >= 0 {
		return v
	}
	return def
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	key := strings.TrimSpace(env.APIKey())
	if key == "" {
		return &core.Result{}, nil
	}
	sum := sha256.Sum256([]byte(key))
	keyHash := hex.EncodeToString(sum[:])
	minInterval := time.Duration(optInt(env, "min_interval_minutes", 15)) * time.Minute

	p.mu.Lock()
	if c, ok := p.cache[keyHash]; ok && env.Now.Sub(c.at) < minInterval && c.res != nil {
		p.mu.Unlock()
		return c.res, nil
	}
	p.mu.Unlock()

	project := opt(env, "project_id")
	if project == "" {
		project = strings.TrimSpace(os.Getenv("OPENAI_PROJECT_ID"))
	}
	start := windowStart(env, optInt(env, "lookback_days", 3))
	end := dayFloor(env.Now).AddDate(0, 0, 1)

	acct := account(env, keyHash, project)
	res := &core.Result{Accounts: []core.Account{acct}, Replace: true}

	c := &client{http: env.HTTP, key: key, project: project}
	costBuckets, costErr := c.pages(ctx, "/v1/organization/costs", "line_item", start, end)
	if costErr == nil {
		res.Events = append(res.Events, costEvents(costBuckets, acct.AccountKey)...)
	}
	usageBuckets, usageErr := c.pages(ctx, "/v1/organization/usage/completions", "model", start, end)
	if usageErr == nil {
		res.Events = append(res.Events, usageEvents(usageBuckets, acct.AccountKey)...)
	}
	if costErr != nil && usageErr != nil {
		return nil, costErr
	}
	err := costErr
	if err == nil {
		err = usageErr
	}
	if err != nil && env.Logf != nil {
		env.Logf("openai: partial data: %v", err)
	}
	if err == nil {
		p.mu.Lock()
		if p.cache == nil {
			p.cache = map[string]cached{}
		}
		p.cache[keyHash] = cached{at: env.Now, res: res}
		p.mu.Unlock()
	}
	return res, err
}

// windowStart: from env.Since (first run: 90 days back), but always re-read the last
// `lookback` days because billing data settles late; capped at 180 days.
func windowStart(env *core.Env, lookback int) time.Time {
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	start := dayFloor(now).AddDate(0, 0, -lookback)
	if !env.Since.IsZero() && env.Since.Before(start) {
		start = dayFloor(env.Since)
	}
	if min := dayFloor(now).AddDate(0, 0, -180); start.Before(min) {
		start = min
	}
	return start
}

func dayFloor(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func account(env *core.Env, keyHash, project string) core.Account {
	label := opt(env, "org_name")
	raw := opt(env, "org_id")
	if raw == "" {
		raw = "admin-key:" + keyHash[:24] // stable per key; the key itself never leaves the machine
	}
	if project != "" {
		raw += "|project:" + project
		if label == "" {
			label = "Project " + project
		}
	}
	if label == "" {
		label = "OpenAI organization"
	}
	return core.Account{
		Provider:    providerID,
		AccountKey:  core.AccountKey("openai:" + raw),
		Label:       label,
		BillingMode: core.BillingAPI,
	}
}

/* ───────── HTTP ───────── */

type page struct {
	Data     []bucket `json:"data"`
	HasMore  bool     `json:"has_more"`
	NextPage *string  `json:"next_page"`
}

type bucket struct {
	StartTime int64    `json:"start_time"`
	EndTime   int64    `json:"end_time"`
	Results   []result `json:"results"`
}

type result struct {
	Object string `json:"object"`
	// costs
	Amount *struct {
		Value    json.Number `json:"value"`
		Currency string      `json:"currency"`
	} `json:"amount"`
	LineItem *string `json:"line_item"`
	// completions usage
	Model             *string `json:"model"`
	InputTokens       int64   `json:"input_tokens"`
	OutputTokens      int64   `json:"output_tokens"`
	InputCachedTokens int64   `json:"input_cached_tokens"`
	NumModelRequests  int64   `json:"num_model_requests"`
}

type client struct {
	http    *http.Client
	key     string
	project string
}

func (c *client) pages(ctx context.Context, path, groupBy string, start, end time.Time) ([]bucket, error) {
	var out []bucket
	for cur := start; cur.Before(end); {
		days := int(end.Sub(cur).Hours() / 24)
		if days > 31 {
			days = 31
		}
		if days < 1 {
			days = 1
		}
		chunkEnd := cur.AddDate(0, 0, days)
		pageTok := ""
		seen := map[string]bool{}
		for n := 0; n < 100; n++ {
			q := url.Values{}
			q.Set("start_time", strconv.FormatInt(cur.Unix(), 10))
			q.Set("end_time", strconv.FormatInt(chunkEnd.Unix(), 10))
			q.Set("bucket_width", "1d")
			q.Set("limit", strconv.Itoa(days))
			q.Add("group_by", groupBy)
			if c.project != "" {
				q.Add("project_ids", c.project)
			}
			if pageTok != "" {
				q.Set("page", pageTok)
			}
			var pg page
			if err := c.get(ctx, baseURL+path+"?"+q.Encode(), &pg); err != nil {
				return out, err
			}
			out = append(out, pg.Data...)
			if !pg.HasMore || pg.NextPage == nil || *pg.NextPage == "" || seen[*pg.NextPage] {
				break
			}
			pageTok = *pg.NextPage
			seen[pageTok] = true
		}
		cur = chunkEnd
	}
	return out, nil
}

func (c *client) get(ctx context.Context, u string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	hc := safehttp.Client(c.http) // never follow credentialed redirects off-host
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	path := req.URL.Path
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("openai %s: HTTP %d (needs an organization Admin API key, sk-admin-…; project/service-account keys cannot read org usage)", path, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("openai %s: rate limited (HTTP 429)", path)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("openai %s: HTTP %d", path, resp.StatusCode)
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("openai %s: bad JSON: %w", path, err)
	}
	return nil
}

/* ───────── mapping ───────── */

// lineItemModel turns a cost line item ("gpt-4o-2024-08-06, input") into a model-ish label so
// billed rows line up with the token rows; non-model items keep their name.
func lineItemModel(li *string) string {
	if li == nil {
		return ""
	}
	s := strings.TrimSpace(*li)
	if i := strings.LastIndex(s, ", "); i > 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

type dayModel struct {
	day   int64
	model string
}

func costEvents(buckets []bucket, accountKey string) []core.UsageEvent {
	agg := map[dayModel]float64{}
	for _, b := range buckets {
		for _, r := range b.Results {
			if r.Amount == nil {
				continue
			}
			if cur := strings.ToLower(r.Amount.Currency); cur != "" && cur != "usd" {
				continue
			}
			v, err := r.Amount.Value.Float64()
			if err != nil {
				continue
			}
			agg[dayModel{b.StartTime, lineItemModel(r.LineItem)}] += v
		}
	}
	out := make([]core.UsageEvent, 0, len(agg))
	for k, v := range agg {
		out = append(out, core.UsageEvent{
			Provider:   providerID,
			AccountKey: accountKey,
			Model:      k.model,
			Time:       time.Unix(k.day, 0).UTC(),
			Source:     core.SourceBillingAPI,
			CostUSD:    v,
		})
	}
	sortEvents(out)
	return out
}

func usageEvents(buckets []bucket, accountKey string) []core.UsageEvent {
	type acc struct {
		tok  core.Tokens
		reqs int64
	}
	agg := map[dayModel]*acc{}
	for _, b := range buckets {
		for _, r := range b.Results {
			model := ""
			if r.Model != nil {
				model = strings.TrimSpace(*r.Model)
			}
			k := dayModel{b.StartTime, model}
			a := agg[k]
			if a == nil {
				a = &acc{}
				agg[k] = a
			}
			cached := min(max(0, r.InputCachedTokens), max(0, r.InputTokens))
			a.tok.Add(core.Tokens{Input: max(0, r.InputTokens) - cached, CacheRead: cached, Output: max(0, r.OutputTokens)})
			a.reqs += r.NumModelRequests
		}
	}
	out := make([]core.UsageEvent, 0, len(agg))
	for k, a := range agg {
		if a.tok.Total() == 0 && a.reqs == 0 {
			continue
		}
		at := time.Unix(k.day, 0).UTC()
		out = append(out, core.UsageEvent{
			Provider:   providerID,
			AccountKey: accountKey,
			Model:      k.model,
			Time:       at,
			Source:     core.SourceProviderAPI,
			Tokens:     a.tok,
			Requests:   int(a.reqs),
			CostUSD:    pricing.CostAt(providerID, k.model, at, a.tok),
		})
	}
	sortEvents(out)
	return out
}

func sortEvents(evs []core.UsageEvent) {
	sort.Slice(evs, func(i, j int) bool {
		if !evs[i].Time.Equal(evs[j].Time) {
			return evs[i].Time.Before(evs[j].Time)
		}
		return evs[i].Model < evs[j].Model
	})
}
