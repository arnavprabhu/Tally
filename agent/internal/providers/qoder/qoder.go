// Package qoder implements the "qoder" provider: Qoder big-model credit usage from
// GET https://qoder.com/api/v2/me/usages/big_model_credits (or qoder.com.cn), authenticated
// by a Cookie header / cURL capture the user pastes via `tally keys set qoder`
// (CodexBar's manual-cookie option; browser cookie import is out of scope).
package qoder

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "qoder"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Qoder",
		Kinds:       []core.Kind{core.KindAPIKey},
		EnvKeys:     []string{"QODER_COOKIE"},
		DefaultOn:   false,
		Description: "Qoder big-model credit usage",
		Docs:        "Paste the Cookie header (or a cURL capture) of qoder.com/account/usage: `tally keys set qoder`",
	}
}

func (provider) Detect(env *core.Env) bool { return env.APIKey() != "" }

// origin picks qoder.com.cn only when the capture clearly targets it (or option site=cn).
func origin(env *core.Env, in kit.CookieInput) string {
	site := strings.ToLower(strings.TrimSpace(env.Options["site"]))
	if site == "cn" || site == "qoder.com.cn" || strings.HasSuffix(strings.ToLower(in.Host), "qoder.com.cn") {
		return "https://qoder.com.cn"
	}
	return "https://qoder.com"
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	raw := env.APIKey()
	if raw == "" {
		return &core.Result{}, nil
	}
	in := kit.ParseCookieInput(raw)
	if in.Cookie == "" {
		return &core.Result{}, errors.New("qoder: key must be a Cookie header or cURL capture from qoder.com")
	}
	return fetch(ctx, env, origin(env, in), in.Cookie)
}

func fetch(ctx context.Context, env *core.Env, base, cookie string) (*core.Result, error) {
	var body map[string]any
	err := kit.FetchJSON(ctx, env.HTTP, "GET", base+"/api/v2/me/usages/big_model_credits", map[string]string{
		"Cookie":           cookie,
		"Accept":           "application/json, text/plain, */*",
		"Accept-Language":  "en-US,en;q=0.9",
		"User-Agent":       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
		"Origin":           base,
		"Referer":          base + "/account/usage",
		"X-Requested-With": "XMLHttpRequest",
		"Bx-V":             "2.5.35",
	}, nil, &body)
	if err != nil {
		if kit.IsAuthError(err) {
			return &core.Result{}, errors.New("qoder: session invalid or expired — paste a fresh cookie with `tally keys set qoder`")
		}
		return &core.Result{}, errors.New("qoder: usage: " + err.Error())
	}
	return parse(body)
}

func field(m map[string]any, camel, snake string) any {
	if v, ok := m[camel]; ok && v != nil {
		return v
	}
	return m[snake]
}

type quota struct{ used, total, remaining float64 }

func parseQuota(summary map[string]any) (quota, *float64, error) {
	if summary == nil {
		return quota{}, nil, errors.New("missing quota summary")
	}
	used, ok1 := kit.Float(field(summary, "usedValue", "used_value"))
	total, ok2 := kit.Float(field(summary, "limitValue", "limit_value"))
	if !ok1 || !ok2 || used < 0 || total < 0 {
		return quota{}, nil, errors.New("invalid quota numbers")
	}
	rem := total - used
	if rem < 0 {
		rem = 0
	}
	if v, ok := kit.Float(field(summary, "remainingValue", "remaining_value")); ok {
		rem = v
	}
	var provided *float64
	if v, ok := kit.Float(field(summary, "usagePercentage", "usage_percentage")); ok {
		provided = &v
	}
	return quota{used, total, rem}, provided, nil
}

func parse(root map[string]any) (*core.Result, error) {
	container := kit.Map(field(root, "totalQuota", "total_quota"))
	base, provided, err := parseQuota(kit.Map(field(container, "quotaSummary", "quota_summary")))
	if err != nil {
		return &core.Result{}, fmt.Errorf("qoder: %w", err)
	}
	if shared := kit.Map(field(root, "sharedQuota", "shared_quota")); shared != nil {
		if sq, _, err := parseQuota(kit.Map(field(shared, "quotaSummary", "quota_summary"))); err == nil {
			base.used += sq.used
			base.total += sq.total
			base.remaining += sq.remaining
			provided = nil
		}
	}
	var resets *time.Time
	if t, ok := kit.ParseTime(field(root, "nextResetAt", "next_reset_at")); ok {
		resets = &t
	}
	l := kit.AmountLimit(id, "", "monthly", "Big model credits", base.used, base.total, "credits", resets)
	if provided != nil {
		l.UsedPercent = core.F64(kit.ClampPct(*provided))
	} else if base.total == 0 {
		l.UsedPercent = core.F64(100)
	}
	return &core.Result{
		Accounts: []core.Account{{Provider: id, BillingMode: core.BillingUnknown}},
		Limits:   []core.Limit{l},
	}, nil
}
