// Package huggingface ports CodexBar's Hugging Face plugin: Inference Providers
// billing (/api/settings/billing/usage-v2), ZeroGPU quota and whoami-v2 identity.
// The token comes from `tally keys set huggingface`, HF_TOKEN/HUGGING_FACE_HUB_TOKEN,
// or the file written by `hf auth login` (~/.cache/huggingface/token).
// The cookie-only prepaid wallet scrape is not ported (browser cookies are out of scope).
package huggingface

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://huggingface.co"

// Provider is the registered Hugging Face provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "huggingface", Name: "Hugging Face", Kinds: []core.Kind{core.KindAPIKey, core.KindLocalAuth},
		EnvKeys: []string{"HF_TOKEN", "HUGGING_FACE_HUB_TOKEN"}, DefaultOn: true,
		Description: "Hugging Face Inference Providers month-to-date spend and ZeroGPU quota",
		Docs:        "HF access token with billing read: `tally keys set huggingface`, HF_TOKEN, or the `hf auth login` token file",
	},
	DetectFn: func(env *core.Env) bool { return token(env) != "" },
	Fetch:    fetch,
}

func init() { gatewaykit.Register(Provider) }

// tokenPath mirrors huggingface_hub: HF_TOKEN_PATH, $HF_HOME/token, $XDG_CACHE_HOME/huggingface/token, ~/.cache/huggingface/token.
func tokenPath(env *core.Env) string {
	if p := strings.TrimSpace(os.Getenv("HF_TOKEN_PATH")); p != "" {
		return expand(env, p)
	}
	if h := strings.TrimSpace(os.Getenv("HF_HOME")); h != "" {
		return filepath.Join(expand(env, h), "token")
	}
	if x := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); x != "" {
		return filepath.Join(expand(env, x), "huggingface", "token")
	}
	home := ""
	if env != nil {
		home = env.Home
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".cache", "huggingface", "token")
}

func expand(env *core.Env, p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home := ""
		if env != nil {
			home = env.Home
		}
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

func token(env *core.Env) string {
	if k := gatewaykit.Key(env); k != "" {
		return k
	}
	data, err := os.ReadFile(tokenPath(env))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	tok := token(env)
	if tok == "" {
		return fmt.Errorf("huggingface: no token — run `tally keys set huggingface`, set HF_TOKEN, or `hf auth login`")
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Hugging Face", gatewaykit.Bearer(tok))

	// Identity first (best effort).
	var who struct {
		Type  string `json:"type"`
		ID    string `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
		IsPro *bool  `json:"isPro"`
	}
	plan := ""
	if err := c.GetJSON(ctx, base+"/api/whoami-v2", nil, &who); err == nil && (who.ID != "" || who.Name != "") {
		if who.IsPro != nil {
			plan = map[bool]string{true: "PRO", false: "Free"}[*who.IsPro]
		}
		r.SetAccount("huggingface:"+gatewaykit.FirstNonEmpty(who.ID, who.Name), gatewaykit.FirstNonEmpty(who.Email, who.Name), plan, core.BillingAPI)
	} else {
		r.SetKeyAccount(tok, "", core.BillingAPI)
	}

	now := r.Now()
	start := gatewaykit.MonthStart(now)
	var usage struct {
		Usage *struct {
			InferenceProviders *struct {
				UsedNanoUSD     *gatewaykit.Num `json:"usedNanoUsd"`
				IncludedNanoUSD *gatewaykit.Num `json:"includedNanoUsd"`
				LimitNanoUSD    *gatewaykit.Num `json:"limitNanoUsd"`
				NumRequests     *gatewaykit.Num `json:"numRequests"`
			} `json:"inferenceProviders"`
		} `json:"usage"`
	}
	u := fmt.Sprintf("%s/api/settings/billing/usage-v2?startDate=%d&endDate=%d", base, start.Unix(), now.Unix())
	if err := c.GetJSON(ctx, u, nil, &usage); err != nil {
		return err
	}
	if usage.Usage == nil || usage.Usage.InferenceProviders == nil || usage.Usage.InferenceProviders.UsedNanoUSD == nil {
		return fmt.Errorf("Hugging Face: billing response format changed")
	}
	ip := usage.Usage.InferenceProviders
	gross := ip.UsedNanoUSD.F() / 1e9
	included := ip.IncludedNanoUSD.F() / 1e9
	billable := gross - included
	if billable < 0 {
		billable = 0
	}
	if lim := ip.LimitNanoUSD.F() / 1e9; lim > 0 {
		r.Window("monthly", "Inference Providers spending limit", billable, lim, "usd", gatewaykit.TimePtr(gatewaykit.NextMonth(now)))
	}
	if included > 0 {
		r.Window("included", "Included inference credit", gross, included, "usd", gatewaykit.TimePtr(gatewaykit.NextMonth(now)))
	}
	r.Event("", start, core.Tokens{}, int(ip.NumRequests.I()), billable, core.SourceBillingAPI)

	// ZeroGPU quota (best effort).
	var gpu struct {
		Base     *gatewaykit.Num `json:"base"`
		Current  *gatewaykit.Num `json:"current"`
		ResetsAt any             `json:"resetsAt"`
	}
	if err := c.GetJSON(ctx, base+"/api/spaces/zero-gpu/quota", nil, &gpu); err == nil && gpu.Base.F() > 0 && gpu.Current != nil {
		used := gpu.Base.F() - gpu.Current.F()
		if used < 0 {
			used = 0
		}
		l := core.Limit{Window: "zerogpu", Label: "ZeroGPU quota (seconds)", Used: core.F64(used), Limit: core.F64(gpu.Base.F()),
			UsedPercent: core.F64(used / gpu.Base.F() * 100), Unit: "seconds"}
		switch v := gpu.ResetsAt.(type) {
		case float64:
			if v > 0 {
				l.ResetsAt = gatewaykit.TimePtr(gatewaykit.UnixTime(v))
			}
		case string:
			l.ResetsAt = gatewaykit.ParseTimePtr(v)
		}
		r.AddLimit(l)
	}
	return nil
}
