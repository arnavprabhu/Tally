// Package deepgram ports CodexBar's Deepgram plugin: Management API
// /projects + /projects/{id}/usage/breakdown (requests, tokens, audio hours).
package deepgram

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.deepgram.com/v1"

// Provider is the registered Deepgram provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "deepgram", Name: "Deepgram", Kinds: gatewaykit.APIKeyKinds, EnvKeys: []string{"DEEPGRAM_API_KEY"}, DefaultOn: true,
		Description: "Deepgram month-to-date requests, tokens and audio hours",
		Docs:        "Deepgram Management API usage breakdown (`tally keys set deepgram` or DEEPGRAM_API_KEY; optional DEEPGRAM_PROJECT_ID / options.project_id, DEEPGRAM_API_URL)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type project struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
}

type breakdown struct {
	Start   string `json:"start"`
	End     string `json:"end"`
	Results []struct {
		Hours         *gatewaykit.Num `json:"hours"`
		TotalHours    *gatewaykit.Num `json:"total_hours"`
		AgentHours    *gatewaykit.Num `json:"agent_hours"`
		TokensIn      *gatewaykit.Num `json:"tokens_in"`
		TokensOut     *gatewaykit.Num `json:"tokens_out"`
		TTSCharacters *gatewaykit.Num `json:"tts_characters"`
		Requests      *gatewaykit.Num `json:"requests"`
	} `json:"results"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "deepgram")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase, "DEEPGRAM_API_URL")
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "Deepgram", map[string]string{"Authorization": "Token " + key})
	var projects []project
	if id := gatewaykit.Setting(env, "project_id", "DEEPGRAM_PROJECT_ID"); id != "" {
		projects = []project{{ProjectID: id}}
	} else {
		var list struct {
			Projects []project `json:"projects"`
		}
		if err := c.GetJSON(ctx, base+"/projects", nil, &list); err != nil {
			return err
		}
		projects = list.Projects
	}
	if len(projects) == 0 {
		r.SetKeyAccount(key, "", core.BillingAPI)
		return fmt.Errorf("Deepgram: no projects returned for this API key")
	}
	ids := make([]string, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ProjectID)
	}
	label := fmt.Sprintf("%d projects", len(projects))
	if len(projects) == 1 {
		label = "Project " + gatewaykit.FirstNonEmpty(projects[0].Name, projects[0].ProjectID)
	}
	r.SetAccount("deepgram:projects:"+strings.Join(ids, ","), label, "", core.BillingAPI)

	now := r.Now()
	start := gatewaykit.MonthStart(now)
	q := "?start=" + start.Format("2006-01-02") + "&end=" + now.Format("2006-01-02")
	var tok core.Tokens
	var requests int
	for _, p := range projects {
		var b breakdown
		if err := c.GetJSON(ctx, base+"/projects/"+url.PathEscape(p.ProjectID)+"/usage/breakdown"+q, nil, &b); err != nil {
			return err
		}
		for _, row := range b.Results {
			tok.Input += row.TokensIn.I()
			tok.Output += row.TokensOut.I()
			requests += int(row.Requests.I())
		}
	}
	// Month-to-date totals are booked at the month's first hour (absolute, Replace).
	r.Event("", start, tok, requests, 0, core.SourceProviderAPI)
	return nil
}
