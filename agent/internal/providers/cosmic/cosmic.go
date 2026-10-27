// Package cosmic ports CodexBar's Cosmic AI plugin:
// GET dapi.cosmicjs.com/v3/projects/usage?project_id=… (AI input/output tokens).
package cosmic

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://dapi.cosmicjs.com"

// Provider is the registered Cosmic provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "cosmic", Name: "Cosmic AI", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"COSMIC_TOKEN"}, DefaultOn: true,
		Description: "Cosmic project AI input/output token allowance",
		Docs:        "Cosmic personal access token (`tally keys set cosmic` or COSMIC_TOKEN) + project ID (options.project_id or COSMIC_PROJECT_ID)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var limitRe = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*([km]?)$`)

// parseLimit accepts numbers or strings like "500k", "1M"; ok=false for "unlimited"/unknown.
func parseLimit(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case string:
		m := limitRe.FindStringSubmatch(strings.TrimSpace(v))
		if m == nil {
			return 0, false
		}
		f, _ := strconv.ParseFloat(m[1], 64)
		switch strings.ToLower(m[2]) {
		case "k":
			f *= 1e3
		case "m":
			f *= 1e6
		}
		return f, true
	}
	return 0, false
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "cosmic")
	if err != nil {
		return err
	}
	project := gatewaykit.Setting(env, "project_id", "COSMIC_PROJECT_ID")
	if project == "" {
		r.SetKeyAccount(key, "", core.BillingSubscription)
		return fmt.Errorf("cosmic: set a project ID (options.project_id or COSMIC_PROJECT_ID)")
	}
	r.SetAccount("cosmic:project:"+project, "Project "+project, "", core.BillingSubscription)
	c := gatewaykit.NewClient(env, "Cosmic AI", gatewaykit.Bearer(key))
	var d struct {
		Usage struct {
			AI *struct {
				InputTokens  *gatewaykit.Num `json:"input_tokens"`
				OutputTokens *gatewaykit.Num `json:"output_tokens"`
			} `json:"ai"`
		} `json:"usage"`
		PlanInfo struct {
			AITokens *struct {
				MaxInput  any `json:"max_input"`
				MaxOutput any `json:"max_output"`
			} `json:"ai_tokens"`
		} `json:"plan_info"`
	}
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	u := base + "/v3/projects/usage?project_id=" + url.QueryEscape(project)
	if err := c.GetJSON(ctx, u, map[string]string{"Origin": "https://app.cosmicjs.com"}, &d); err != nil {
		return err
	}
	if d.Usage.AI == nil {
		return fmt.Errorf("Cosmic AI: unrecognized project AI-token usage response")
	}
	var maxIn, maxOut any
	if d.PlanInfo.AITokens != nil {
		maxIn, maxOut = d.PlanInfo.AITokens.MaxInput, d.PlanInfo.AITokens.MaxOutput
	}
	add := func(window, label string, used *gatewaykit.Num, rawLimit any) {
		if used == nil {
			return
		}
		if lim, ok := parseLimit(rawLimit); ok {
			r.Window(window, label, used.F(), lim, "tokens", nil)
		} else {
			r.AddLimit(core.Limit{Window: window, Label: label, Used: core.F64(used.F()), Unit: "tokens"})
		}
	}
	add("input_tokens", "AI input tokens", d.Usage.AI.InputTokens, maxIn)
	add("output_tokens", "AI output tokens", d.Usage.AI.OutputTokens, maxOut)
	return nil
}
