// Package doubao ports CodexBar's Doubao (Volcengine Ark) provider, AK/SK path:
// Coding Plan quota (GetCodingPlanUsage) and Agent Plan quota (GetAFPUsage) from
// the Volcengine OpenAPI (open.volcengineapi.com), signed with Volcengine V4
// (HMAC-SHA256). CodexBar's other paths are not ported: the Ark API-key probe
// sends a (billable) 1-token chat completion, and the arkcli path shells out to a CLI.
package doubao

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "doubao"

var (
	codingPlanURL = "https://open.volcengineapi.com/?Action=GetCodingPlanUsage&Version=2024-01-01"
	agentPlanURL  = "https://open.volcengineapi.com/?Action=GetAFPUsage&Version=2024-01-01"

	akEnv     = []string{"VOLCENGINE_ACCESS_KEY_ID", "VOLCENGINE_ACCESS_KEY", "VOLC_ACCESSKEY", "DOUBAO_ACCESS_KEY_ID"}
	skEnv     = []string{"VOLCENGINE_SECRET_ACCESS_KEY", "VOLCENGINE_SECRET_KEY", "VOLCENGINE_ACCESS_KEY_SECRET", "VOLC_SECRETKEY", "DOUBAO_SECRET_ACCESS_KEY"}
	regionEnv = []string{"VOLCENGINE_REGION", "VOLCENGINE_REGION_ID", "VOLC_REGION", "DOUBAO_REGION"}
)

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Doubao (Volcengine Ark)",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     nil, // Ark API keys (ARK_API_KEY) cannot read plan usage; AK/SK env vars are read directly
			DefaultOn:   true,
			Description: "Doubao Coding Plan / Agent Plan 5-hour, weekly and monthly quota (Volcengine AK/SK)",
			Docs:        "tally keys set doubao with \"AccessKeyID:SecretAccessKey\", or VOLCENGINE_ACCESS_KEY_ID + VOLCENGINE_SECRET_ACCESS_KEY; region option/VOLCENGINE_REGION (default cn-beijing)",
		},
		DetectFn: func(env *core.Env) bool { _, _, ok := creds(env); return ok },
		Fetch:    fetch,
	})
}

// creds returns AK/SK from the configured "AK:SK" value or env vars.
func creds(env *core.Env) (ak, sk string, ok bool) {
	if k := apikit.Key(env); k != "" {
		if i := strings.IndexAny(k, ":\n "); i > 0 {
			ak, sk = strings.TrimSpace(k[:i]), strings.TrimSpace(k[i+1:])
			return ak, sk, ak != "" && sk != ""
		}
	}
	ak, sk = apikit.Setting(env, "access_key_id", akEnv...), apikit.Setting(env, "secret_access_key", skEnv...)
	return ak, sk, ak != "" && sk != ""
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	ak, sk, ok := creds(env)
	if !ok {
		if apikit.Key(env) != "" {
			return fmt.Errorf("doubao: expected \"AccessKeyID:SecretAccessKey\" — Ark API keys cannot read plan usage")
		}
		return fmt.Errorf("doubao: no Volcengine AK/SK configured — run `tally keys set doubao`")
	}
	region := apikit.Setting(env, "region", regionEnv...)
	if region == "" {
		region = "cn-beijing"
	}
	c := apikit.NewClient(env, "Doubao", nil)
	now := r.Now()

	var coding struct {
		Result struct {
			Status          string   `json:"Status"`
			UpdateTimestamp *float64 `json:"UpdateTimestamp"`
			QuotaUsage      []struct {
				Level          string   `json:"Level"`
				Percent        float64  `json:"Percent"`
				ResetTimestamp *float64 `json:"ResetTimestamp"`
			} `json:"QuotaUsage"`
		} `json:"Result"`
	}
	if err := signedPost(ctx, c, codingPlanURL, ak, sk, region, now, &coding); err != nil {
		return err
	}
	plan := ""
	if len(coding.Result.QuotaUsage) > 0 {
		plan = "Coding Plan"
	}
	r.SetAccount(id+":ak:"+ak, "AK …"+tail(ak), plan, core.BillingSubscription)
	for _, q := range coding.Result.QuotaUsage {
		window, label := levelWindow(q.Level)
		if window == "" {
			continue
		}
		var resets *time.Time
		if q.ResetTimestamp != nil && *q.ResetTimestamp > 0 {
			resets = apikit.TimePtr(apikit.UnixTime(*q.ResetTimestamp))
		}
		r.Percent(window, label, q.Percent, resets)
	}

	var agent struct {
		Result map[string]*struct {
			Quota     float64  `json:"Quota"`
			Used      float64  `json:"Used"`
			ResetTime *float64 `json:"ResetTime"`
		} `json:"Result"`
	}
	if err := signedPost(ctx, c, agentPlanURL, ak, sk, region, now, &agent); err == nil {
		for _, w := range []struct{ key, window, label string }{
			{"AFPFiveHour", "agent_session", "Agent Plan 5-hour"},
			{"AFPWeekly", "agent_weekly", "Agent Plan weekly"},
			{"AFPMonthly", "agent_monthly", "Agent Plan monthly"},
		} {
			p := agent.Result[w.key]
			if p == nil || p.Quota <= 0 {
				continue
			}
			var resets *time.Time
			if p.ResetTime != nil && *p.ResetTime > 0 {
				resets = apikit.TimePtr(time.UnixMilli(int64(*p.ResetTime)))
			}
			r.Window(w.window, w.label, p.Used, p.Quota, "credits", resets)
			if r.Account.PlanName == "" {
				r.Account.PlanName = "Agent Plan"
			}
		}
	} else if !apikit.IsStatus(err, 403, 404) {
		apikit.Logf(env, "doubao: agent plan usage unavailable: %v", err)
	}
	return nil
}

// levelWindow maps Coding Plan quota levels (plus agent_/coding_team_/agent_team_ prefixes).
func levelWindow(level string) (string, string) {
	l := strings.ToLower(strings.TrimSpace(level))
	prefix, label := "", ""
	for _, p := range []struct{ p, w, l string }{
		{"agent_team_", "agent_team_", "Agent Plan (team) "},
		{"coding_team_", "coding_team_", "Coding Plan (team) "},
		{"agent_", "agent_", "Agent Plan "},
	} {
		if strings.HasPrefix(l, p.p) {
			prefix, label, l = p.w, p.l, strings.TrimPrefix(l, p.p)
			break
		}
	}
	switch l {
	case "session", "5-hour", "five_hour", "5h":
		return prefix + "session", label + "5-hour"
	case "weekly", "week":
		return prefix + "weekly", label + "weekly"
	case "monthly", "month":
		return prefix + "monthly", label + "monthly"
	}
	return "", ""
}

func signedPost(ctx context.Context, c *apikit.Client, rawURL, ak, sk, region string, now time.Time, out any) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	headers := Sign("POST", u, nil, ak, sk, region, now)
	return c.PostJSON(ctx, rawURL, []byte{}, headers, out)
}

// Sign returns the headers for a Volcengine V4 (HMAC-SHA256) signed request.
func Sign(method string, u *url.URL, body []byte, ak, sk, region string, now time.Time) map[string]string {
	const service, terminator, algorithm = "ark", "request", "HMAC-SHA256"
	const signedHeaders = "content-type;host;x-content-sha256;x-date"
	contentType := "application/x-www-form-urlencoded; charset=utf-8"
	ts := now.UTC().Format("20060102T150405Z")
	date := now.UTC().Format("20060102")
	sum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(sum[:])
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonical := strings.Join([]string{
		method, path, canonicalQuery(u.Query()),
		"content-type:" + contentType,
		"host:" + u.Host,
		"x-content-sha256:" + payloadHash,
		"x-date:" + ts,
		"",
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := date + "/" + region + "/" + service + "/" + terminator
	ch := sha256.Sum256([]byte(canonical))
	toSign := strings.Join([]string{algorithm, ts, scope, hex.EncodeToString(ch[:])}, "\n")
	k := hmacSHA(hmacSHA(hmacSHA(hmacSHA([]byte(sk), date), region), service), terminator)
	sig := hex.EncodeToString(hmacSHA(k, toSign))
	return map[string]string{
		"Content-Type":     contentType,
		"X-Date":           ts,
		"X-Content-Sha256": payloadHash,
		"Authorization":    fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s", algorithm, ak, scope, signedHeaders, sig),
	}
}

func hmacSHA(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func canonicalQuery(q url.Values) string {
	type kv struct{ k, v string }
	var pairs []kv
	for k, vs := range q {
		for _, v := range vs {
			pairs = append(pairs, kv{enc(k), enc(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func enc(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func tail(s string) string {
	if len(s) <= 8 {
		return ""
	}
	return s[len(s)-4:]
}
