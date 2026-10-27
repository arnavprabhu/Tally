// Package azureopenai collects Azure OpenAI / Azure AI Foundry spend from the Azure Cost
// Management Query API using a service principal the user supplies (client-credentials OAuth,
// in memory). Daily cost grouped by ServiceName + Meter, filtered to OpenAI / Cognitive Services
// / Foundry services → SourceBillingAPI.
//
// CodexBar's Azure OpenAI provider only sends a (billable) chat-completion probe to validate a
// deployment and reads no usage; Tally reads actual billed cost instead. Per-deployment token
// metrics (Azure Monitor) would need resource ids and are not implemented.
package azureopenai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const providerID = "azureopenai"

var (
	loginBase = "https://login.microsoftonline.com"
	mgmtBase  = "https://management.azure.com"
)

const defaultServiceFilter = `(?i)openai|cognitive|foundry`

func init() { core.Register(&Provider{}) }

// Provider implements core.Provider for Azure OpenAI.
type Provider struct {
	mu     sync.Mutex
	at     time.Time
	scope  string
	events []core.UsageEvent
}

func (p *Provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "Azure OpenAI",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"AZURE_CLIENT_SECRET"},
		DefaultOn:   true,
		Description: "Azure OpenAI / AI Foundry: daily billed cost from Azure Cost Management (service principal)",
		Docs:        "Service principal with Cost Management Reader: tally keys set azureopenai (client secret; env AZURE_CLIENT_SECRET) + options/env tenant_id (AZURE_TENANT_ID), client_id (AZURE_CLIENT_ID), subscription_id (AZURE_SUBSCRIPTION_ID) or scope; optional service_filter, interval_hours",
	}
}

type config struct {
	tenant, clientID, secret, scope, subscription string
}

func opt(env *core.Env, k string) string {
	if env.Options == nil {
		return ""
	}
	return strings.TrimSpace(env.Options[k])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func resolveConfig(env *core.Env) (config, bool) {
	c := config{
		tenant:       firstNonEmpty(opt(env, "tenant_id"), os.Getenv("AZURE_TENANT_ID")),
		clientID:     firstNonEmpty(opt(env, "client_id"), os.Getenv("AZURE_CLIENT_ID")),
		secret:       firstNonEmpty(env.APIKey(), os.Getenv("AZURE_CLIENT_SECRET")),
		subscription: firstNonEmpty(opt(env, "subscription_id"), os.Getenv("AZURE_SUBSCRIPTION_ID")),
		scope:        opt(env, "scope"),
	}
	if c.scope == "" && c.subscription != "" {
		c.scope = "/subscriptions/" + c.subscription
	}
	if c.scope != "" && !strings.HasPrefix(c.scope, "/") {
		c.scope = "/" + c.scope
	}
	return c, c.tenant != "" && c.clientID != "" && c.secret != "" && c.scope != ""
}

func (p *Provider) Detect(env *core.Env) bool {
	_, ok := resolveConfig(env)
	return ok
}

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	c, ok := resolveConfig(env)
	if !ok {
		return &core.Result{}, nil
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	hc := safehttp.Client(env.HTTP) // never follow credentialed redirects off-host
	label := opt(env, "label")
	if label == "" {
		id := strings.TrimPrefix(c.scope, "/subscriptions/")
		if len(id) > 8 {
			id = id[:8] + "…"
		}
		label = "Azure " + id
	}
	acct := core.Account{Provider: providerID, AccountKey: core.AccountKey("azure:" + strings.ToLower(c.scope)), Label: label, BillingMode: core.BillingAPI}
	res := &core.Result{Accounts: []core.Account{acct}, Replace: true}

	filter := opt(env, "service_filter")
	if filter == "" {
		filter = defaultServiceFilter
	}
	re, err := regexp.Compile(filter)
	if err != nil {
		return res, fmt.Errorf("azureopenai: bad service_filter: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	interval := 4 * time.Hour
	if v, err := strconv.Atoi(opt(env, "interval_hours")); err == nil && v >= 0 {
		interval = time.Duration(v) * time.Hour
	}
	if p.scope == c.scope && !p.at.IsZero() && now.Sub(p.at) < interval {
		res.Events = p.events
		return res, nil
	}

	tok, err := token(ctx, hc, c)
	if err != nil {
		return res, err
	}
	start := dayFloor(now).AddDate(0, 0, -3)
	if !env.Since.IsZero() && env.Since.Before(start) {
		start = dayFloor(env.Since)
	}
	if m := dayFloor(now).AddDate(0, 0, -90); start.Before(m) {
		start = m
	}
	end := dayFloor(now).AddDate(0, 0, 1).Add(-time.Second)
	evs, err := queryCosts(ctx, hc, tok, c.scope, start, end, re, acct.AccountKey, env.Logf)
	if err != nil {
		return res, err
	}
	p.at, p.scope, p.events = now, c.scope, evs
	res.Events = evs
	return res, nil
}

func dayFloor(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func token(ctx context.Context, hc *http.Client, c config) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", c.clientID)
	form.Set("client_secret", c.secret)
	form.Set("scope", "https://management.azure.com/.default")
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginBase+"/"+url.PathEscape(c.tenant)+"/oauth2/v2.0/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("azureopenai: Entra token endpoint HTTP %d (check tenant/client id/secret)", resp.StatusCode)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(b, &tr) != nil || tr.AccessToken == "" {
		return "", errors.New("azureopenai: token response missing access_token")
	}
	return tr.AccessToken, nil
}

type queryResponse struct {
	Properties struct {
		NextLink *string `json:"nextLink"`
		Columns  []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"columns"`
		Rows [][]any `json:"rows"`
	} `json:"properties"`
}

func queryCosts(ctx context.Context, hc *http.Client, tok, scope string, start, end time.Time, re *regexp.Regexp, acctKey string, logf func(string, ...any)) ([]core.UsageEvent, error) {
	body, _ := json.Marshal(map[string]any{
		"type":       "ActualCost",
		"timeframe":  "Custom",
		"timePeriod": map[string]string{"from": start.Format(time.RFC3339), "to": end.Format(time.RFC3339)},
		"dataset": map[string]any{
			"granularity": "Daily",
			"aggregation": map[string]any{"totalCost": map[string]string{"name": "Cost", "function": "Sum"}},
			"grouping": []map[string]string{
				{"type": "Dimension", "name": "ServiceName"},
				{"type": "Dimension", "name": "Meter"},
			},
		},
	})
	u := mgmtBase + scope + "/providers/Microsoft.CostManagement/query?api-version=2023-11-01"
	type key struct {
		day   time.Time
		model string
	}
	agg := map[key]float64{}
	skippedCurrency := ""
	seen := map[string]bool{}
	for i := 0; i < 50 && u != ""; i++ {
		var qr queryResponse
		if err := post(ctx, hc, u, tok, body, &qr); err != nil {
			return nil, err
		}
		idx := map[string]int{}
		for j, c := range qr.Properties.Columns {
			idx[strings.ToLower(c.Name)] = j
		}
		costCol, ok := idx["cost"]
		if !ok {
			costCol, ok = idx["pretaxcost"]
		}
		dateCol, ok2 := idx["usagedate"]
		if !ok || !ok2 {
			return nil, errors.New("azureopenai: unexpected Cost Management columns")
		}
		svcCol, hasSvc := idx["servicename"]
		meterCol, hasMeter := idx["meter"]
		curCol, hasCur := idx["currency"]
		for _, row := range qr.Properties.Rows {
			cell := func(j int, has bool) any {
				if !has || j >= len(row) {
					return nil
				}
				return row[j]
			}
			svc, _ := cell(svcCol, hasSvc).(string)
			if !re.MatchString(svc) {
				continue
			}
			if cur, _ := cell(curCol, hasCur).(string); cur != "" && !strings.EqualFold(cur, "USD") {
				skippedCurrency = cur
				continue
			}
			cost, ok := num(cell(costCol, true))
			if !ok {
				continue
			}
			day, ok := usageDate(cell(dateCol, true))
			if !ok {
				continue
			}
			meter, _ := cell(meterCol, hasMeter).(string)
			model := strings.TrimSpace(meter)
			if model == "" {
				model = svc
			}
			agg[key{day, model}] += cost
		}
		next := ""
		if qr.Properties.NextLink != nil {
			next = *qr.Properties.NextLink
		}
		if next == "" || seen[next] || !strings.HasPrefix(next, mgmtBase) {
			break
		}
		seen[next] = true
		u = next
	}
	if skippedCurrency != "" && logf != nil {
		logf("azureopenai: skipped costs billed in %s (only USD is reported)", skippedCurrency)
	}
	out := make([]core.UsageEvent, 0, len(agg))
	for k, v := range agg {
		out = append(out, core.UsageEvent{Provider: providerID, AccountKey: acctKey, Model: k.model, Time: k.day,
			Source: core.SourceBillingAPI, CostUSD: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].Model < out[j].Model
	})
	return out, nil
}

func post(ctx context.Context, hc *http.Client, u, tok string, body []byte, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("azureopenai: Cost Management throttled (HTTP 429)")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("azureopenai: Cost Management HTTP %d (grant the service principal Cost Management Reader on the scope)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("azureopenai: Cost Management HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(b, v)
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// usageDate parses UsageDate (number 20261025, or an ISO date string).
func usageDate(v any) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		s := strconv.FormatInt(int64(x), 10)
		t, err := time.Parse("20060102", s)
		return t.UTC(), err == nil
	case string:
		for _, layout := range []string{"20060102", "2006-01-02", time.RFC3339, "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, x); err == nil {
				return dayFloor(t), true
			}
		}
	}
	return time.Time{}, false
}
