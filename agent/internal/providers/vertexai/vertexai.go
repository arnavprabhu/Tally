// Package vertexai collects Google Vertex AI per-model token usage from Cloud Monitoring
// (aiplatform.googleapis.com/publisher/online_serving/token_count + model_invocation_count,
// hourly) using Application Default Credentials (gcloud ADC authorized_user or a service-account
// key). Access tokens are minted in memory only; credential files are never modified.
//
// CodexBar's Vertex provider reads ADC + Cloud Monitoring quota series; Tally reads the
// publisher-model token metrics instead (actual usage, priced at API-equivalent rates).
// Claude-on-Vertex usage that Claude Code logs locally ("@" model ids) is the claude
// provider's job; this provider reports server-side totals for the GCP project.
package vertexai

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const providerID = "vertexai"

var (
	monitoringBase  = "https://monitoring.googleapis.com"
	defaultTokenURI = "https://oauth2.googleapis.com/token"
)

const scope = "https://www.googleapis.com/auth/monitoring.read"

func init() { core.Register(&Provider{}) }

// Provider implements core.Provider for Vertex AI.
type Provider struct {
	mu       sync.Mutex
	token    string
	tokenExp time.Time
	tokenFor string
	at       time.Time
	events   []core.UsageEvent
	project  string
}

func (p *Provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "Vertex AI",
		Kinds:       []core.Kind{core.KindLocalAuth},
		DefaultOn:   false, // ADC is common on dev machines; opt in explicitly
		Description: "Google Vertex AI: hourly per-model tokens from Cloud Monitoring (gcloud ADC / service account)",
		Docs:        "gcloud auth application-default login (or GOOGLE_APPLICATION_CREDENTIALS=<sa.json>) + project (option project_id / GOOGLE_CLOUD_PROJECT / gcloud config); needs monitoring.timeSeries.list. Options: credentials_file, project_id, interval_minutes",
	}
}

func opt(env *core.Env, k string) string {
	if env.Options == nil {
		return ""
	}
	return strings.TrimSpace(env.Options[k])
}

/* ───────── credentials / project ───────── */

type adcFile struct {
	Type           string `json:"type"`
	ClientID       string `json:"client_id"`
	ClientSecret   string `json:"client_secret"`
	RefreshToken   string `json:"refresh_token"`
	QuotaProjectID string `json:"quota_project_id"`
	ClientEmail    string `json:"client_email"`
	PrivateKey     string `json:"private_key"`
	PrivateKeyID   string `json:"private_key_id"`
	TokenURI       string `json:"token_uri"`
	ProjectID      string `json:"project_id"`
}

func gcloudDir(env *core.Env) string {
	if d := os.Getenv("CLOUDSDK_CONFIG"); d != "" {
		return d
	}
	return filepath.Join(env.Home, ".config", "gcloud")
}

func credentialsPath(env *core.Env) string {
	if p := opt(env, "credentials_file"); p != "" {
		if strings.HasPrefix(p, "~/") {
			p = filepath.Join(env.Home, p[2:])
		}
		return p
	}
	if p := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); p != "" {
		return p
	}
	return filepath.Join(gcloudDir(env), "application_default_credentials.json")
}

func loadADC(env *core.Env) (*adcFile, error) {
	b, err := os.ReadFile(credentialsPath(env))
	if err != nil {
		return nil, err
	}
	var a adcFile
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	switch a.Type {
	case "authorized_user":
		if a.RefreshToken == "" || a.ClientID == "" {
			return nil, errors.New("vertexai: ADC authorized_user file is incomplete")
		}
	case "service_account":
		if a.ClientEmail == "" || a.PrivateKey == "" {
			return nil, errors.New("vertexai: service account key is incomplete")
		}
	default:
		return nil, fmt.Errorf("vertexai: unsupported credential type %q", a.Type)
	}
	return &a, nil
}

func resolveProject(env *core.Env, a *adcFile) string {
	if p := opt(env, "project_id"); p != "" {
		return p
	}
	for _, k := range []string{"GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "CLOUDSDK_CORE_PROJECT"} {
		if p := strings.TrimSpace(os.Getenv(k)); p != "" {
			return p
		}
	}
	if a != nil && a.ProjectID != "" {
		return a.ProjectID
	}
	if p := gcloudConfigProject(env); p != "" {
		return p
	}
	if a != nil {
		return a.QuotaProjectID
	}
	return ""
}

func gcloudConfigProject(env *core.Env) string {
	dir := gcloudDir(env)
	name := "default"
	if b, err := os.ReadFile(filepath.Join(dir, "active_config")); err == nil && strings.TrimSpace(string(b)) != "" {
		name = strings.TrimSpace(string(b))
	}
	b, err := os.ReadFile(filepath.Join(dir, "configurations", "config_"+name))
	if err != nil {
		return ""
	}
	in := false
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "[") {
			in = ln == "[core]"
			continue
		}
		if in {
			if k, v, ok := strings.Cut(ln, "="); ok && strings.TrimSpace(k) == "project" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func (p *Provider) Detect(env *core.Env) bool {
	a, err := loadADC(env)
	return err == nil && resolveProject(env, a) != ""
}

/* ───────── OAuth (in memory) ───────── */

func (p *Provider) accessToken(ctx context.Context, hc *http.Client, a *adcFile, now time.Time) (string, error) {
	id := a.ClientEmail + "|" + a.ClientID
	if p.token != "" && p.tokenFor == id && now.Add(2*time.Minute).Before(p.tokenExp) {
		return p.token, nil
	}
	form := url.Values{}
	tokenURI := defaultTokenURI
	switch a.Type {
	case "authorized_user":
		form.Set("grant_type", "refresh_token")
		form.Set("client_id", a.ClientID)
		form.Set("client_secret", a.ClientSecret)
		form.Set("refresh_token", a.RefreshToken)
	case "service_account":
		if a.TokenURI != "" {
			tokenURI = a.TokenURI
		}
		jwt, err := signJWT(a, tokenURI, now)
		if err != nil {
			return "", err
		}
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
		form.Set("assertion", jwt)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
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
		return "", fmt.Errorf("vertexai: token endpoint HTTP %d (re-run `gcloud auth application-default login`)", resp.StatusCode)
	}
	var tr struct {
		AccessToken string  `json:"access_token"`
		ExpiresIn   float64 `json:"expires_in"`
	}
	if json.Unmarshal(b, &tr) != nil || tr.AccessToken == "" {
		return "", errors.New("vertexai: token response missing access_token")
	}
	if tr.ExpiresIn <= 0 {
		tr.ExpiresIn = 3000
	}
	p.token, p.tokenFor, p.tokenExp = tr.AccessToken, id, now.Add(time.Duration(tr.ExpiresIn)*time.Second)
	return p.token, nil
}

func signJWT(a *adcFile, aud string, now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(a.PrivateKey))
	if block == nil {
		return "", errors.New("vertexai: bad service account private key")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rk, ok := k.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("vertexai: service account key is not RSA")
		}
		key = rk
	} else if k, err2 := x509.ParsePKCS1PrivateKey(block.Bytes); err2 == nil {
		key = k
	} else {
		return "", errors.New("vertexai: cannot parse service account key")
	}
	hdr := map[string]string{"alg": "RS256", "typ": "JWT"}
	if a.PrivateKeyID != "" {
		hdr["kid"] = a.PrivateKeyID
	}
	claims := map[string]any{"iss": a.ClientEmail, "scope": scope, "aud": aud, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	hb, _ := json.Marshal(hdr)
	cb, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(hb) + "." + enc.EncodeToString(cb)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

/* ───────── collect ───────── */

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	a, err := loadADC(env)
	if errors.Is(err, fs.ErrNotExist) {
		return &core.Result{}, nil // not configured: quiet skip (Detect normally filters this)
	}
	if err != nil {
		// A broken credential must surface as an error, not a silent "success".
		return &core.Result{}, fmt.Errorf("vertexai: application default credentials unusable: %w", err)
	}
	project := resolveProject(env, a)
	if project == "" {
		return &core.Result{}, errors.New("vertexai: no GCP project configured (set option project_id or GOOGLE_CLOUD_PROJECT)")
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	hc := safehttp.Client(env.HTTP) // never follow credentialed redirects off-host
	label := opt(env, "label")
	if label == "" {
		label = "GCP " + project
	}
	acct := core.Account{Provider: providerID, AccountKey: core.AccountKey("gcp:" + project), Label: label, BillingMode: core.BillingAPI}
	res := &core.Result{Accounts: []core.Account{acct}, Replace: true}

	p.mu.Lock()
	defer p.mu.Unlock()
	interval := 60 * time.Minute
	if v, err := strconv.Atoi(opt(env, "interval_minutes")); err == nil && v >= 0 {
		interval = time.Duration(v) * time.Minute
	}
	if p.project == project && !p.at.IsZero() && now.Sub(p.at) < interval {
		res.Events = p.events
		return res, nil
	}
	tok, err := p.accessToken(ctx, hc, a, now)
	if err != nil {
		return res, err
	}
	start := now.Add(-48 * time.Hour)
	if !env.Since.IsZero() && env.Since.Before(start) {
		start = env.Since
	}
	if m := now.Add(-30 * 24 * time.Hour); start.Before(m) {
		start = m
	}
	start = start.UTC().Truncate(time.Hour)
	end := now.UTC().Truncate(time.Hour).Add(time.Hour)
	mc := &monClient{http: hc, token: tok, project: project}
	tokSeries, err := mc.list(ctx, "aiplatform.googleapis.com/publisher/online_serving/token_count", start, end, []string{"resource.label.model_user_id", "metric.label.type"})
	if err != nil {
		return res, err
	}
	invSeries, invErr := mc.list(ctx, "aiplatform.googleapis.com/publisher/online_serving/model_invocation_count", start, end, []string{"resource.label.model_user_id"})
	res.Events = buildEvents(tokSeries, invSeries, acct.AccountKey)
	p.at, p.events, p.project = now, res.Events, project
	if invErr != nil && env.Logf != nil {
		env.Logf("vertexai: invocation counts unavailable: %v", invErr)
	}
	return res, nil
}

type timeSeries struct {
	Metric struct {
		Labels map[string]string `json:"labels"`
	} `json:"metric"`
	Resource struct {
		Labels map[string]string `json:"labels"`
	} `json:"resource"`
	Points []struct {
		Interval struct {
			StartTime string `json:"startTime"`
			EndTime   string `json:"endTime"`
		} `json:"interval"`
		Value struct {
			Int64Value  *string  `json:"int64Value"`
			DoubleValue *float64 `json:"doubleValue"`
		} `json:"value"`
	} `json:"points"`
}

type monClient struct {
	http    *http.Client
	token   string
	project string
}

func (m *monClient) list(ctx context.Context, metric string, start, end time.Time, groupBy []string) ([]timeSeries, error) {
	var out []timeSeries
	pageTok := ""
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		q := url.Values{}
		q.Set("filter", fmt.Sprintf(`metric.type="%s"`, metric))
		q.Set("interval.startTime", start.Format(time.RFC3339))
		q.Set("interval.endTime", end.Format(time.RFC3339))
		q.Set("aggregation.alignmentPeriod", "3600s")
		q.Set("aggregation.perSeriesAligner", "ALIGN_SUM")
		q.Set("aggregation.crossSeriesReducer", "REDUCE_SUM")
		for _, g := range groupBy {
			q.Add("aggregation.groupByFields", g)
		}
		q.Set("view", "FULL")
		if pageTok != "" {
			q.Set("pageToken", pageTok)
		}
		u := monitoringBase + "/v3/projects/" + url.PathEscape(m.project) + "/timeSeries?" + q.Encode()
		var page struct {
			TimeSeries    []timeSeries `json:"timeSeries"`
			NextPageToken string       `json:"nextPageToken"`
		}
		if err := m.get(ctx, u, &page); err != nil {
			return out, err
		}
		out = append(out, page.TimeSeries...)
		if page.NextPageToken == "" || seen[page.NextPageToken] {
			break
		}
		pageTok = page.NextPageToken
		seen[pageTok] = true
	}
	return out, nil
}

func (m *monClient) get(ctx context.Context, u string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Accept", "application/json")
	resp, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("vertexai: Cloud Monitoring HTTP %d (needs monitoring.timeSeries.list on the project)", resp.StatusCode)
	}
	return json.Unmarshal(b, v)
}

func pointHour(start, end string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, start); err == nil && start != end {
		return t.UTC().Truncate(time.Hour), true
	}
	t, err := time.Parse(time.RFC3339Nano, end)
	if err != nil {
		return time.Time{}, false
	}
	// Aligned points are stamped at the bucket end.
	return t.UTC().Add(-time.Nanosecond).Truncate(time.Hour), true
}

func buildEvents(tokSeries, invSeries []timeSeries, acctKey string) []core.UsageEvent {
	type key struct {
		hour  int64
		model string
	}
	type acc struct {
		tok  core.Tokens
		reqs int64
	}
	agg := map[key]*acc{}
	get := func(k key) *acc {
		a := agg[k]
		if a == nil {
			a = &acc{}
			agg[k] = a
		}
		return a
	}
	val := func(i64 *string, d *float64) int64 {
		if i64 != nil {
			n, _ := strconv.ParseInt(*i64, 10, 64)
			return n
		}
		if d != nil {
			return int64(*d + 0.5)
		}
		return 0
	}
	for _, ts := range tokSeries {
		model := strings.TrimSpace(ts.Resource.Labels["model_user_id"])
		if model == "" {
			continue
		}
		typ := strings.ToLower(ts.Metric.Labels["type"])
		for _, pt := range ts.Points {
			h, ok := pointHour(pt.Interval.StartTime, pt.Interval.EndTime)
			if !ok {
				continue
			}
			n := val(pt.Value.Int64Value, pt.Value.DoubleValue)
			a := get(key{h.Unix(), model})
			switch {
			case strings.Contains(typ, "output"), strings.Contains(typ, "response"), strings.Contains(typ, "candidate"):
				a.tok.Output += n
			case strings.Contains(typ, "cache"):
				a.tok.CacheRead += n
			default:
				a.tok.Input += n
			}
		}
	}
	for _, ts := range invSeries {
		model := strings.TrimSpace(ts.Resource.Labels["model_user_id"])
		if model == "" {
			continue
		}
		for _, pt := range ts.Points {
			if h, ok := pointHour(pt.Interval.StartTime, pt.Interval.EndTime); ok {
				get(key{h.Unix(), model}).reqs += val(pt.Value.Int64Value, pt.Value.DoubleValue)
			}
		}
	}
	var out []core.UsageEvent
	for k, a := range agg {
		if a.tok.Total() == 0 && a.reqs == 0 {
			continue
		}
		at := time.Unix(k.hour, 0).UTC()
		out = append(out, core.UsageEvent{Provider: providerID, AccountKey: acctKey, Model: k.model,
			Time: at, Source: core.SourceProviderAPI, Tokens: a.tok,
			Requests: int(a.reqs), CostUSD: pricing.CostAt(providerID, k.model, at, a.tok)})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].Model < out[j].Model
	})
	return out
}
