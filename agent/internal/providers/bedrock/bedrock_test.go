package bedrock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// AWS SigV4 test suite "get-vanilla".
func TestSignV4Vanilla(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://example.amazonaws.com/", nil)
	signV4(req, nil, creds{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"},
		"us-east-1", "service", time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("signature mismatch:\n got %s\nwant %s", got, want)
	}
}

func TestCollect(t *testing.T) {
	now := time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC)
	h1 := time.Date(2026, 10, 26, 13, 0, 0, 0, time.UTC).Unix()
	var ceCalls, cwCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIATEST/") {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/sts/":
			fmt.Fprint(w, `<GetCallerIdentityResponse><GetCallerIdentityResult><Account>123456789012</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`)
		case r.Header.Get("X-Amz-Target") == "AWSInsightsIndexService.GetCostAndUsage":
			ceCalls++
			var req map[string]any
			_ = json.Unmarshal(body, &req)
			if req["Granularity"] != "DAILY" {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"ResultsByTime":[{"TimePeriod":{"Start":"2026-10-25","End":"2026-10-26"},"Groups":[
				{"Keys":["Amazon Bedrock"],"Metrics":{"UnblendedCost":{"Amount":"1.50","Unit":"USD"}}},
				{"Keys":["Claude Sonnet 4.5 (Amazon Bedrock Edition)"],"Metrics":{"UnblendedCost":{"Amount":"2.25","Unit":"USD"}}},
				{"Keys":["Amazon EC2"],"Metrics":{"UnblendedCost":{"Amount":"99","Unit":"USD"}}}]}]}`)
		case r.Header.Get("X-Amz-Target") == "GraniteServiceVersion20100801.GetMetricData":
			cwCalls++
			fmt.Fprintf(w, `{"MetricDataResults":[
				{"Id":"inp","Label":"anthropic.claude-sonnet-4-5-20250929-v1:0","Timestamps":[%d],"Values":[1000]},
				{"Id":"outp","Label":"anthropic.claude-sonnet-4-5-20250929-v1:0","Timestamps":[%d],"Values":[200]},
				{"Id":"cread","Label":"anthropic.claude-sonnet-4-5-20250929-v1:0","Timestamps":[%d],"Values":[5000]},
				{"Id":"inv","Label":"anthropic.claude-sonnet-4-5-20250929-v1:0","Timestamps":[%d],"Values":[4]}]}`, h1, h1, h1, h1)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ceEndpoint = srv.URL + "/ce/"
	stsEndpoint = srv.URL + "/sts/"
	cwEndpoint = func(string) string { return srv.URL + "/cw/" }

	env := (&core.Env{Now: now, HTTP: srv.Client(), Home: t.TempDir(),
		Options: map[string]string{"access_key_id": "AKIATEST", "region": "us-west-2"}}).WithAPIKey("secret")
	p := &Provider{}
	if !p.Detect(env) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Accounts) != 1 || res.Accounts[0].Label != "AWS 123456789012" || !res.Replace {
		t.Fatalf("account: %+v", res.Accounts)
	}
	var billed float64
	var tok core.Tokens
	reqs := 0
	for _, e := range res.Events {
		switch e.Source {
		case core.SourceBillingAPI:
			billed += e.CostUSD
		case core.SourceProviderAPI:
			tok.Add(e.Tokens)
			reqs += e.Requests
			if e.Time.Unix() != h1 || e.Model != "anthropic.claude-sonnet-4-5-20250929-v1:0" {
				t.Fatalf("cw event: %+v", e)
			}
		}
	}
	if billed != 3.75 || tok != (core.Tokens{Input: 1000, Output: 200, CacheRead: 5000}) || reqs != 4 {
		t.Fatalf("billed=%v tok=%+v reqs=%d", billed, tok, reqs)
	}
	// Second collect within the throttle windows: no new Cost Explorer / CloudWatch requests,
	// same (idempotent, Replace) events.
	env.Now = now.Add(10 * time.Minute)
	res2, _ := p.Collect(context.Background(), env)
	if ceCalls != 1 || cwCalls != 1 || len(res2.Events) != len(res.Events) {
		t.Fatalf("throttle: ce=%d cw=%d events %d vs %d", ceCalls, cwCalls, len(res2.Events), len(res.Events))
	}
}

func TestCredsFromProfileFile(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".aws"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".aws", "credentials"), []byte("[default]\naws_access_key_id = AKIADEF\naws_secret_access_key = s1\n[work]\naws_access_key_id=AKIAWORK\naws_secret_access_key=s2\n"), 0o600)
	_ = os.WriteFile(filepath.Join(home, ".aws", "config"), []byte("[profile work]\nregion = eu-west-1\n"), 0o600)
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "")
	t.Setenv("AWS_CONFIG_FILE", "")
	env := &core.Env{Home: home, Options: map[string]string{"profile": "work"}}
	c, ok := resolveCreds(env)
	if !ok || c.AccessKeyID != "AKIAWORK" || c.SecretAccessKey != "s2" {
		t.Fatalf("profile creds: %+v %v", c.AccessKeyID, ok)
	}
	if r := regions(env); len(r) != 1 || r[0] != "eu-west-1" {
		t.Fatalf("region: %v", r)
	}
	if _, ok := resolveCreds(&core.Env{Home: t.TempDir()}); ok {
		t.Fatal("no creds expected")
	}
}

// One region failing must not shrink usage already collected from it: each region's
// last good CloudWatch result is kept until that region answers again.
func TestCloudWatchRegionFailureKeepsCache(t *testing.T) {
	now := time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC)
	h := time.Date(2026, 10, 26, 13, 0, 0, 0, time.UTC)
	failWest := false
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/sts/":
			fmt.Fprint(w, `<GetCallerIdentityResponse><GetCallerIdentityResult><Account>123456789012</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`)
		case strings.HasPrefix(r.URL.Path, "/cw/"):
			region := strings.Trim(strings.TrimPrefix(r.URL.Path, "/cw/"), "/")
			calls[region]++
			if region == "us-west-2" && failWest {
				w.WriteHeader(500)
				fmt.Fprint(w, `{"__type":"InternalFailure"}`)
				return
			}
			fmt.Fprintf(w, `{"MetricDataResults":[{"Id":"inp","Label":"anthropic.claude-sonnet-4-5-20250929-v1:0","Timestamps":[%d],"Values":[100]}]}`, h.Unix())
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	stsEndpoint = srv.URL + "/sts/"
	cwEndpoint = func(region string) string { return srv.URL + "/cw/" + region + "/" }

	p := &Provider{}
	collect := func(at time.Time) (int64, error) {
		env := (&core.Env{Now: at, HTTP: srv.Client(), Home: t.TempDir(), Options: map[string]string{
			"access_key_id": "AKIATEST", "regions": "us-east-1,us-west-2", "cost_explorer": "false"}}).WithAPIKey("secret")
		res, err := p.Collect(context.Background(), env)
		var in int64
		for _, e := range res.Events {
			if e.Time.Equal(h) {
				in += e.Tokens.Input
			}
		}
		return in, err
	}
	if in, err := collect(now); err != nil || in != 200 {
		t.Fatalf("first collect: %d tokens, err %v", in, err)
	}
	failWest = true
	in, err := collect(now.Add(61 * time.Minute))
	if err == nil {
		t.Fatal("expected the us-west-2 error to be reported")
	}
	if in != 200 {
		t.Fatalf("partial failure shrank hour %v to %d tokens, want 200", h, in)
	}
	// The failed region is retried on the next sync; the healthy one waits for its interval.
	failWest = false
	east := calls["us-east-1"]
	if in, err := collect(now.Add(66 * time.Minute)); err != nil || in != 200 {
		t.Fatalf("recovery collect: %d tokens, err %v", in, err)
	}
	if calls["us-east-1"] != east {
		t.Fatalf("healthy region re-queried before its interval (%d → %d calls)", east, calls["us-east-1"])
	}
}
