// Package coderabbit reports CodeRabbit review counts, usage-billing state and the
// billing period reset by running the logged-in CodeRabbit CLI (`coderabbit usage`, with
// CODERABBIT_CLI_DISABLE_AUTO_UPDATE=true). The CLI owns authentication; its credential
// files are never read. Port of CodexBar Providers/CodeRabbit.
package coderabbit

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "coderabbit"

var (
	findCLI = func(env *core.Env) string {
		if b := idekit.FindBinary(idekit.Home(env), "coderabbit", "CODERABBIT_CLI_PATH"); b != "" {
			return b
		}
		return idekit.FindBinary(idekit.Home(env), "cr", "")
	}
	runCLI = func(ctx context.Context, bin string) (string, error) {
		return idekit.RunCommand(ctx, 20*time.Second, bin, []string{"usage"}, "CODERABBIT_CLI_DISABLE_AUTO_UPDATE=true")
	}
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "CodeRabbit",
			Kinds:       []core.Kind{core.KindLocalAuth},
			DefaultOn:   true,
			Description: "CodeRabbit reviews this billing period",
			Docs:        "Install the CodeRabbit CLI and run `coderabbit auth login`; Tally runs `coderabbit usage`",
		},
		DetectFn:  func(env *core.Env) bool { return findCLI(env) != "" },
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	bin := findCLI(env)
	if bin == "" {
		return nil, idekit.Errf(id, "coderabbit CLI not found")
	}
	out, err := runCLI(ctx, bin)
	if strings.TrimSpace(out) == "" && err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(out)
}

// parse handles the "Label : value" report of `coderabbit usage`.
func parse(text string) (*core.Result, error) {
	text = idekit.StripANSI(text)
	fields := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if v != "" && fields[k] == "" {
			fields[k] = v
		}
	}
	reviews, revErr := strconv.Atoi(fields["your reviews"])
	if revErr != nil && fields["usage billing"] == "" && fields["period resets"] == "" {
		lower := strings.ToLower(text)
		for _, s := range []string{"not authenticated", "please log in", "auth login", "authentication required", "unauthorized", "no session found"} {
			if strings.Contains(lower, s) {
				return nil, idekit.Errf(id, "not logged in; run `coderabbit auth login`")
			}
		}
		return nil, idekit.Errf(id, "could not parse `coderabbit usage` output")
	}
	label := fields["organization"]
	if label == "" {
		label = fields["user"]
	}
	raw := strings.TrimSpace(fields["user"] + "@" + fields["organization"])
	if raw == "@" {
		raw = ""
	}
	b := idekit.NewBuilder(id).Account(raw, label, fields["plan"], core.BillingUnknown, nil)
	var reset *time.Time
	if t := idekit.ParseTime(fields["period resets"]); !t.IsZero() {
		reset = &t
	}
	if revErr == nil && reviews >= 0 {
		b.Counter("reviews", "Reviews this period", "requests", float64(reviews), reset)
	}
	return b.Result(), nil
}
