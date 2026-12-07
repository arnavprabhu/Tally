// Package bedrock collects AWS Bedrock spend and token usage with AWS credentials the user
// supplies (env / config options / static ~/.aws/credentials profile):
//
//   - Cost Explorer GetCostAndUsage (daily, grouped by SERVICE, services containing "Bedrock")
//     → SourceBillingAPI. AWS bills $0.01 per Cost Explorer request, so this is throttled
//     (default every 6h per agent process; option ce_interval_hours, cost_explorer=false).
//   - CloudWatch GetMetricData on AWS/Bedrock {ModelId} (InputTokenCount, OutputTokenCount,
//     CacheRead/WriteInputTokenCount, Invocations; hourly) → SourceProviderAPI with
//     API-equivalent cost (option cloudwatch=false, cw_interval_minutes default 60).
//   - STS GetCallerIdentity for the account id.
//
// Port of CodexBar's Bedrock provider (BedrockUsageStats / BedrockCloudWatchUsage), extended
// to per-model hourly CloudWatch series. SSO / assume-role profiles are not resolved (that
// needs the AWS CLI or SDK); export credentials into the environment instead.
package bedrock

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

const providerID = "bedrock"

// Endpoint overrides (tests).
var (
	ceEndpoint  = "https://ce.us-east-1.amazonaws.com/"
	stsEndpoint = "https://sts.amazonaws.com/"
	cwEndpoint  = func(region string) string {
		suffix := "amazonaws.com"
		if strings.HasPrefix(region, "cn-") {
			suffix = "amazonaws.com.cn"
		}
		return "https://monitoring." + region + "." + suffix + "/"
	}
)

func init() { core.Register(&Provider{}) }

// Provider implements core.Provider for AWS Bedrock.
type Provider struct {
	mu    sync.Mutex
	ceAt  time.Time
	ceEvs []core.UsageEvent
	// CloudWatch is cached per region so one region failing keeps that region's last
	// good series instead of replacing the combined (authoritative) totals with the
	// other regions' partial view.
	cwAt    map[string]time.Time
	cwEvs   map[string][]core.UsageEvent
	acctKey string
	account *core.Account
}

func (p *Provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "AWS Bedrock",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"AWS_SECRET_ACCESS_KEY"},
		DefaultOn:   false, // Cost Explorer requests are billed by AWS; opt in explicitly
		Description: "AWS Bedrock: daily spend (Cost Explorer) + hourly per-model tokens (CloudWatch)",
		Docs:        "AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY[/AWS_SESSION_TOKEN] or a static ~/.aws/credentials profile (AWS_PROFILE); needs ce:GetCostAndUsage, cloudwatch:GetMetricData. Options: access_key_id, profile, region(s), cost_explorer, cloudwatch, ce_interval_hours. Cost Explorer costs $0.01/request",
	}
}

func opt(env *core.Env, k string) string {
	if env.Options == nil {
		return ""
	}
	return strings.TrimSpace(env.Options[k])
}

func optBool(env *core.Env, k string, def bool) bool {
	switch strings.ToLower(opt(env, k)) {
	case "0", "false", "no", "off":
		return false
	case "1", "true", "yes", "on":
		return true
	}
	return def
}

func optInt(env *core.Env, k string, def int) int {
	if v, err := strconv.Atoi(opt(env, k)); err == nil && v >= 0 {
		return v
	}
	return def
}

/* ───────── credentials ───────── */

func resolveCreds(env *core.Env) (creds, bool) {
	c := creds{
		AccessKeyID:     opt(env, "access_key_id"),
		SecretAccessKey: strings.TrimSpace(env.APIKey()),
		SessionToken:    opt(env, "session_token"),
	}
	if c.SecretAccessKey == "" {
		c.SecretAccessKey = opt(env, "secret_access_key")
	}
	if c.AccessKeyID == "" {
		c.AccessKeyID = strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID"))
	}
	if c.SecretAccessKey == "" {
		c.SecretAccessKey = strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY"))
	}
	if c.SessionToken == "" && c.AccessKeyID == strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID")) {
		c.SessionToken = strings.TrimSpace(os.Getenv("AWS_SESSION_TOKEN"))
	}
	if c.AccessKeyID != "" && c.SecretAccessKey != "" {
		return c, true
	}
	// Static profile from the shared credentials file.
	sec := iniSection(credentialsFile(env), profileName(env))
	if sec["aws_access_key_id"] != "" && sec["aws_secret_access_key"] != "" {
		return creds{sec["aws_access_key_id"], sec["aws_secret_access_key"], sec["aws_session_token"]}, true
	}
	return creds{}, false
}

func profileName(env *core.Env) string {
	if p := opt(env, "profile"); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("AWS_PROFILE")); p != "" {
		return p
	}
	return "default"
}

func credentialsFile(env *core.Env) string {
	if f := os.Getenv("AWS_SHARED_CREDENTIALS_FILE"); f != "" {
		return f
	}
	return filepath.Join(env.Home, ".aws", "credentials")
}

func configFile(env *core.Env) string {
	if f := os.Getenv("AWS_CONFIG_FILE"); f != "" {
		return f
	}
	return filepath.Join(env.Home, ".aws", "config")
}

func regions(env *core.Env) []string {
	var out []string
	add := func(s string) {
		for _, r := range strings.Split(s, ",") {
			if r = strings.TrimSpace(r); r != "" {
				out = append(out, r)
			}
		}
	}
	add(opt(env, "regions"))
	if len(out) == 0 {
		add(opt(env, "region"))
	}
	if len(out) == 0 {
		add(os.Getenv("AWS_REGION"))
	}
	if len(out) == 0 {
		add(os.Getenv("AWS_DEFAULT_REGION"))
	}
	if len(out) == 0 {
		name := profileName(env)
		sec := iniSection(configFile(env), "profile "+name)
		if name == "default" && sec["region"] == "" {
			sec = iniSection(configFile(env), "default")
		}
		add(sec["region"])
	}
	if len(out) == 0 {
		out = []string{"us-east-1"}
	}
	return out
}

func iniSection(path, section string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		ln := strings.TrimSpace(sc.Text())
		if ln == "" || ln[0] == '#' || ln[0] == ';' {
			continue
		}
		if ln[0] == '[' {
			in = strings.TrimSpace(strings.Trim(ln, "[]")) == section
			continue
		}
		if in {
			if k, v, ok := strings.Cut(ln, "="); ok {
				out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
	}
	return out
}

func (p *Provider) Detect(env *core.Env) bool {
	_, ok := resolveCreds(env)
	return ok
}

/* ───────── collect ───────── */

func (p *Provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	c, ok := resolveCreds(env)
	if !ok {
		return &core.Result{}, nil
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	// X-Amz-Security-Token is a custom header net/http would forward across hosts.
	hc := safehttp.Client(env.HTTP)
	api := &awsClient{http: hc, creds: c, now: func() time.Time { return time.Now() }}

	p.mu.Lock()
	defer p.mu.Unlock()

	var errs []string
	if p.account == nil || p.acctKey != c.AccessKeyID {
		acct, err := api.callerAccount(ctx)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			label := opt(env, "label")
			if label == "" {
				label = "AWS " + acct
			}
			p.account = &core.Account{Provider: providerID, AccountKey: core.AccountKey("aws:" + acct), Label: label, BillingMode: core.BillingAPI}
			p.acctKey = c.AccessKeyID
			p.ceAt, p.ceEvs = time.Time{}, nil
			p.cwAt, p.cwEvs = nil, nil
		}
	}
	acctKey := ""
	res := &core.Result{Replace: true}
	if p.account != nil {
		acctKey = p.account.AccountKey
		res.Accounts = []core.Account{*p.account}
	}

	if optBool(env, "cost_explorer", true) {
		// Cost Explorer bills $0.01/request: never query it more than hourly, even
		// with ce_interval_hours=0.
		interval := time.Duration(max(optInt(env, "ce_interval_hours", 6), 1)) * time.Hour
		if p.ceAt.IsZero() || now.Sub(p.ceAt) >= interval {
			start := dayStart(env, now, 3, 90)
			evs, err := api.costExplorer(ctx, start, dayFloor(now).AddDate(0, 0, 1), acctKey)
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				p.ceAt, p.ceEvs = now, evs
			}
		}
		res.Events = append(res.Events, p.ceEvs...)
	}
	if optBool(env, "cloudwatch", true) {
		interval := time.Duration(optInt(env, "cw_interval_minutes", 60)) * time.Minute
		if p.cwAt == nil {
			p.cwAt, p.cwEvs = map[string]time.Time{}, map[string][]core.UsageEvent{}
		}
		start := hourStart(env, now, 48*time.Hour, 14*24*time.Hour)
		var all []core.UsageEvent
		for _, region := range regions(env) {
			// A failed region has no timestamp, so it is retried on the next sync.
			if at := p.cwAt[region]; at.IsZero() || now.Sub(at) >= interval {
				evs, err := api.cloudWatch(ctx, region, start, now, acctKey)
				if err != nil {
					errs = append(errs, region+": "+err.Error())
					delete(p.cwAt, region)
				} else {
					p.cwAt[region], p.cwEvs[region] = now, evs
				}
			}
			all = append(all, p.cwEvs[region]...)
		}
		res.Events = append(res.Events, mergeHourModel(all)...)
	}
	if len(errs) > 0 {
		return res, fmt.Errorf("bedrock: %s", strings.Join(errs, "; "))
	}
	return res, nil
}

func dayFloor(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// dayStart re-reads at least `lookback` days and goes back to env.Since on the first run.
func dayStart(env *core.Env, now time.Time, lookback, maxDays int) time.Time {
	start := dayFloor(now).AddDate(0, 0, -lookback)
	if !env.Since.IsZero() && env.Since.Before(start) {
		start = dayFloor(env.Since)
	}
	if m := dayFloor(now).AddDate(0, 0, -maxDays); start.Before(m) {
		start = m
	}
	return start
}

func hourStart(env *core.Env, now time.Time, lookback, maxBack time.Duration) time.Time {
	start := now.Add(-lookback)
	if !env.Since.IsZero() && env.Since.Before(start) {
		start = env.Since
	}
	if m := now.Add(-maxBack); start.Before(m) {
		start = m
	}
	return start.UTC().Truncate(time.Hour)
}

/* ───────── AWS calls ───────── */

type awsClient struct {
	http  *http.Client
	creds creds
	now   func() time.Time
}

func (a *awsClient) do(ctx context.Context, endpoint, region, service, contentType, target string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if target != "" {
		req.Header.Set("X-Amz-Target", target)
	}
	signV4(req, body, a.creds, region, service, a.now())
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return b, fmt.Errorf("%s: HTTP %d%s", service, resp.StatusCode, awsErrType(b))
	}
	return b, nil
}

var reErrType = regexp.MustCompile(`"__type"\s*:\s*"(?:[^"#]*#)?([A-Za-z]+)"|<Code>([A-Za-z]+)</Code>`)

func awsErrType(b []byte) string {
	if m := reErrType.FindSubmatch(b); m != nil {
		if len(m[1]) > 0 {
			return " (" + string(m[1]) + ")"
		}
		return " (" + string(m[2]) + ")"
	}
	return ""
}

func (a *awsClient) callerAccount(ctx context.Context) (string, error) {
	b, err := a.do(ctx, stsEndpoint, "us-east-1", "sts", "application/x-www-form-urlencoded; charset=utf-8", "",
		[]byte("Action=GetCallerIdentity&Version=2011-06-15"))
	if err != nil {
		return "", err
	}
	var r struct {
		Account string `xml:"GetCallerIdentityResult>Account"`
	}
	if err := xml.Unmarshal(b, &r); err != nil || r.Account == "" {
		return "", fmt.Errorf("sts: unexpected GetCallerIdentity response")
	}
	return strings.TrimSpace(r.Account), nil
}

type ceResponse struct {
	ResultsByTime []struct {
		TimePeriod struct{ Start, End string }
		Groups     []struct {
			Keys    []string
			Metrics map[string]struct{ Amount, Unit string }
		}
		Total map[string]struct{ Amount, Unit string }
	}
	NextPageToken string
}

func (a *awsClient) costExplorer(ctx context.Context, start, end time.Time, acctKey string) ([]core.UsageEvent, error) {
	agg := map[[2]string]float64{}
	token := ""
	for i := 0; i < 20; i++ {
		req := map[string]any{
			"TimePeriod":  map[string]string{"Start": start.Format("2006-01-02"), "End": end.Format("2006-01-02")},
			"Granularity": "DAILY",
			"Metrics":     []string{"UnblendedCost"},
			"GroupBy":     []map[string]string{{"Type": "DIMENSION", "Key": "SERVICE"}},
		}
		if token != "" {
			req["NextPageToken"] = token
		}
		body, _ := json.Marshal(req)
		b, err := a.do(ctx, ceEndpoint, "us-east-1", "ce", "application/x-amz-json-1.1", "AWSInsightsIndexService.GetCostAndUsage", body)
		if err != nil {
			if bytes.Contains(b, []byte("DataUnavailableException")) {
				return nil, nil // no cost data yet → zero usage (CodexBar behaviour)
			}
			return nil, err
		}
		var r ceResponse
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("ce: bad JSON")
		}
		for _, rt := range r.ResultsByTime {
			for _, g := range rt.Groups {
				if len(g.Keys) == 0 || !strings.Contains(strings.ToLower(g.Keys[0]), "bedrock") {
					continue
				}
				m, ok := g.Metrics["UnblendedCost"]
				if !ok || (m.Unit != "" && !strings.EqualFold(m.Unit, "USD")) {
					continue
				}
				v, err := strconv.ParseFloat(m.Amount, 64)
				if err != nil {
					continue
				}
				agg[[2]string{rt.TimePeriod.Start, g.Keys[0]}] += v
			}
		}
		if r.NextPageToken == "" || r.NextPageToken == token {
			break
		}
		token = r.NextPageToken
	}
	var out []core.UsageEvent
	for k, v := range agg {
		day, err := time.Parse("2006-01-02", k[0])
		if err != nil {
			continue
		}
		out = append(out, core.UsageEvent{Provider: providerID, AccountKey: acctKey, Model: k[1], Time: day.UTC(),
			Source: core.SourceBillingAPI, CostUSD: v})
	}
	sortEvents(out)
	return out, nil
}

var cwMetrics = []struct{ id, name string }{
	{"inp", "InputTokenCount"},
	{"outp", "OutputTokenCount"},
	{"cread", "CacheReadInputTokenCount"},
	{"cwrite", "CacheWriteInputTokenCount"},
	{"inv", "Invocations"},
}

type cwResponse struct {
	MetricDataResults []struct {
		ID         string    `json:"Id"`
		Label      string    `json:"Label"`
		Timestamps []float64 `json:"Timestamps"`
		Values     []float64 `json:"Values"`
	} `json:"MetricDataResults"`
	NextToken string `json:"NextToken"`
}

func (a *awsClient) cloudWatch(ctx context.Context, region string, start, end time.Time, acctKey string) ([]core.UsageEvent, error) {
	type key struct {
		hour  int64
		model string
	}
	type acc struct {
		tok  core.Tokens
		reqs float64
	}
	agg := map[key]*acc{}
	queries := make([]map[string]any, 0, len(cwMetrics))
	for _, m := range cwMetrics {
		queries = append(queries, map[string]any{
			"Id":         m.id,
			"Expression": fmt.Sprintf(`SEARCH('{AWS/Bedrock,ModelId} MetricName="%s"', 'Sum', 3600)`, m.name),
			"Label":      "${PROP('Dim.ModelId')}",
			"ReturnData": true,
		})
	}
	token := ""
	for i := 0; i < 50; i++ {
		payload := map[string]any{
			"StartTime":         start.Unix(),
			"EndTime":           end.Unix(),
			"ScanBy":            "TimestampAscending",
			"MetricDataQueries": queries,
		}
		if token != "" {
			payload["NextToken"] = token
		}
		body, _ := json.Marshal(payload)
		b, err := a.do(ctx, cwEndpoint(region), region, "monitoring", "application/x-amz-json-1.0", "GraniteServiceVersion20100801.GetMetricData", body)
		if err != nil {
			return nil, err
		}
		var r cwResponse
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("cloudwatch: bad JSON")
		}
		for _, res := range r.MetricDataResults {
			model := modelFromLabel(res.Label)
			if model == "" {
				continue
			}
			for j, ts := range res.Timestamps {
				if j >= len(res.Values) {
					break
				}
				v := int64(res.Values[j] + 0.5)
				k := key{time.Unix(int64(ts), 0).UTC().Truncate(time.Hour).Unix(), model}
				x := agg[k]
				if x == nil {
					x = &acc{}
					agg[k] = x
				}
				switch res.ID {
				case "inp":
					x.tok.Input += v
				case "outp":
					x.tok.Output += v
				case "cread":
					x.tok.CacheRead += v
				case "cwrite":
					x.tok.CacheWrite += v
				case "inv":
					x.reqs += res.Values[j]
				}
			}
		}
		if r.NextToken == "" || r.NextToken == token {
			break
		}
		token = r.NextToken
	}
	var out []core.UsageEvent
	for k, x := range agg {
		if x.tok.Total() == 0 && x.reqs == 0 {
			continue
		}
		at := time.Unix(k.hour, 0).UTC()
		out = append(out, core.UsageEvent{Provider: providerID, AccountKey: acctKey, Model: k.model,
			Time: at, Source: core.SourceProviderAPI, Tokens: x.tok,
			Requests: int(x.reqs + 0.5), CostUSD: pricing.CostAt(providerID, k.model, at, x.tok)})
	}
	sortEvents(out)
	return out, nil
}

// modelFromLabel extracts the ModelId from a series label (dynamic label = ModelId; default
// SEARCH labels may be "<MetricName> <ModelId>").
func modelFromLabel(label string) string {
	label = strings.TrimSpace(label)
	for _, m := range cwMetrics {
		label = strings.TrimSpace(strings.TrimPrefix(label, m.name))
	}
	if strings.Contains(label, "${") {
		return ""
	}
	return label
}

func mergeHourModel(evs []core.UsageEvent) []core.UsageEvent {
	type key struct {
		t int64
		m string
	}
	idx := map[key]int{}
	var out []core.UsageEvent
	for _, e := range evs {
		k := key{e.Time.Unix(), e.Model}
		if i, ok := idx[k]; ok {
			out[i].Tokens.Add(e.Tokens)
			out[i].Requests += e.Requests
			out[i].CostUSD += e.CostUSD
			continue
		}
		idx[k] = len(out)
		out = append(out, e)
	}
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
