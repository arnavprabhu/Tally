// Package bifrost ports CodexBar's Bifrost plugin (Maxim Bifrost gateway):
// GET {base}/api/governance/virtual-keys/quota with the x-bf-vk virtual key.
package bifrost

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

// Provider is the registered Bifrost provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "bifrost", Name: "Bifrost", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"BIFROST_API_KEY"}, DefaultOn: true,
		Description: "Bifrost virtual-key budgets and token/request rate limits",
		Docs:        "Self-hosted Bifrost: virtual key (`tally keys set bifrost` or BIFROST_API_KEY) + base URL (options.base_url or BIFROST_BASE_URL)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type budget struct {
	ID                      string          `json:"id"`
	SourceName              string          `json:"source_name"`
	MaxLimit                *gatewaykit.Num `json:"max_limit"`
	CurrentUsage            *gatewaykit.Num `json:"current_usage"`
	ResetDuration           string          `json:"reset_duration"`
	LastReset               string          `json:"last_reset"`
	OverrideAmount          *gatewaykit.Num `json:"override_amount"`
	OverrideMode            string          `json:"override_mode"`
	OverrideCyclesRemaining *gatewaykit.Num `json:"override_cycles_remaining"`
}

type rateLimit map[string]any

type scope struct {
	Provider   string      `json:"provider"`
	ModelName  string      `json:"model_name"`
	Budgets    []budget    `json:"budgets"`
	RateLimits []rateLimit `json:"rate_limits"`
	RateLimit  rateLimit   `json:"rate_limit"`
}

var (
	extendedRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)([dwMQY])$`)
	partRe     = regexp.MustCompile(`(\d+(?:\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h)`)
	unitSec    = map[string]float64{"Y": 31536000, "Q": 7776000, "M": 2592000, "w": 604800, "d": 86400, "h": 3600, "m": 60, "s": 1,
		"ms": 1e-3, "us": 1e-6, "µs": 1e-6, "μs": 1e-6, "ns": 1e-9}
	windowNames = map[string]string{"1h": "hourly", "1d": "daily", "1w": "weekly", "1M": "monthly", "1Q": "quarterly", "1Y": "yearly"}
)

// duration parses Go durations and Bifrost's calendar suffixes (d w M Q Y).
func duration(raw string) float64 {
	if raw == "" {
		return 0
	}
	if m := extendedRe.FindStringSubmatch(raw); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		return f * unitSec[m[2]]
	}
	parts := partRe.FindAllStringSubmatch(raw, -1)
	total, joined := 0.0, ""
	for _, p := range parts {
		joined += p[0]
		f, _ := strconv.ParseFloat(p[1], 64)
		total += f * unitSec[p[2]]
	}
	if joined != raw {
		return 0
	}
	return total
}

// nextReset projects the next reset for fixed (non-calendar) periods only.
func nextReset(raw, last string, now time.Time) *time.Time {
	sec := duration(raw)
	if sec <= 0 || extendedRe.MatchString(raw) {
		return nil
	}
	start, ok := gatewaykit.ParseTime(last)
	if !ok {
		return nil
	}
	period := time.Duration(sec * float64(time.Second))
	n := int64(0)
	if now.After(start) {
		n = int64(now.Sub(start) / period)
	}
	t := start.Add(time.Duration(n+1) * period)
	return &t
}

func num(m rateLimit, k string) (float64, bool) {
	v, ok := m[k].(float64)
	return v, ok
}

func str(m rateLimit, k string) string {
	v, _ := m[k].(string)
	return v
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "bifrost")
	if err != nil {
		return err
	}
	base := gatewaykit.SelfHostedURL(env, "", "BIFROST_BASE_URL")
	if base == "" {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("bifrost: set the gateway base URL (options.base_url or BIFROST_BASE_URL)")
	}
	c := gatewaykit.NewClient(env, "Bifrost", map[string]string{"x-bf-vk": key})
	var root struct {
		scope
		IsActive       *bool   `json:"is_active"`
		VirtualKeyName string  `json:"virtual_key_name"`
		ProviderCfgs   []scope `json:"provider_configs"`
		ModelCfgs      []scope `json:"model_configs"`
	}
	if err := c.GetJSON(ctx, base+"/api/governance/virtual-keys/quota", nil, &root); err != nil {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return err
	}
	if root.VirtualKeyName != "" {
		r.SetAccount("bifrost:"+base+":vk:"+root.VirtualKeyName, root.VirtualKeyName, "", core.BillingAPI)
	} else {
		r.SetKeyAccount(key, "", core.BillingAPI)
	}
	now := r.Now()
	type named struct {
		prefix, title string
		s             scope
	}
	scopes := []named{{"", "", root.scope}}
	for i, s := range root.ProviderCfgs {
		scopes = append(scopes, named{fmt.Sprintf("provider_%d_", i), "Provider " + gatewaykit.FirstNonEmpty(s.Provider, strconv.Itoa(i+1)), s})
	}
	for i, s := range root.ModelCfgs {
		scopes = append(scopes, named{fmt.Sprintf("model_%d_", i), "Model " + gatewaykit.FirstNonEmpty(s.ModelName, strconv.Itoa(i+1)), s})
	}
	for _, sc := range scopes {
		for _, b := range sc.s.Budgets {
			if b.ID == "" {
				continue
			}
			limit := b.MaxLimit.F()
			if amt := b.OverrideAmount.F(); amt > 0 && (b.OverrideMode == "forever" || (b.OverrideMode == "cycles" && b.OverrideCyclesRemaining.F() > 0)) {
				limit += amt
			}
			if limit <= 0 {
				continue
			}
			window := windowNames[b.ResetDuration]
			if window == "" {
				window = "budget"
			}
			if sc.prefix != "" || window == "budget" {
				window = sc.prefix + "budget_" + b.ID
			}
			label := gatewaykit.FirstNonEmpty(b.SourceName, "Budget")
			if sc.title != "" {
				label = sc.title + " · " + label
			}
			r.Window(window, label, b.CurrentUsage.F(), limit, "usd", nextReset(b.ResetDuration, b.LastReset, now))
		}
		limits := sc.s.RateLimits
		if len(limits) == 0 && sc.s.RateLimit != nil {
			limits = []rateLimit{sc.s.RateLimit}
		}
		for i, rl := range limits {
			for _, dim := range []struct{ key, unit string }{{"token", "tokens"}, {"request", "requests"}} {
				max, ok := num(rl, dim.key+"_max_limit")
				if !ok || max <= 0 {
					continue
				}
				used, _ := num(rl, dim.key+"_current_usage")
				label := gatewaykit.FirstNonEmpty(str(rl, "source_name"), "Rate limit") + " " + dim.unit
				if sc.title != "" {
					label = sc.title + " · " + label
				}
				r.Window(fmt.Sprintf("%s%s_%d", sc.prefix, dim.unit, i), label, used, max, dim.unit,
					nextReset(str(rl, dim.key+"_reset_duration"), str(rl, dim.key+"_last_reset"), now))
			}
		}
	}
	if root.IsActive != nil && !*root.IsActive && len(r.Limits()) == 0 {
		return fmt.Errorf("Bifrost: virtual key is inactive and has no budgets or rate limits")
	}
	return nil
}
