// Package opencode implements the "opencode" provider: OpenCode CLI token usage from its
// local SQLite history (~/.local/share/opencode/opencode.db) plus, optionally, OpenCode
// Console quota/spend via a manually pasted opencode.ai Cookie header.
//
// OpenCode Go (`opencode-go` backend) rows are reported by the separate "opencodego"
// provider and excluded here so nothing is counted twice.
package opencode

import (
	"context"
	"errors"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "opencode"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "OpenCode",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindAPIKey},
		EnvKeys:     []string{"OPENCODE_COOKIE"},
		DefaultOn:   true,
		Description: "OpenCode CLI token usage + recorded cost from its local SQLite history",
		Docs:        "Reads ~/.local/share/opencode/opencode.db (OPENCODE_DB, XDG_DATA_HOME); optional Console quota/spend via `tally keys set opencode` with an opencode.ai Cookie header",
	}
}

func dbPath(env *core.Env) string {
	if p := strings.TrimSpace(env.Options["db_path"]); p != "" {
		return kit.ExpandHome(env.Home, p)
	}
	return kit.OpenCodeDBPath(env.Home, "opencode", "OPENCODE_DB")
}

func (provider) Detect(env *core.Env) bool {
	return kit.Exists(dbPath(env)) || env.APIKey() != ""
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error

	rows, err := kit.ScanOpenCodeDB(ctx, dbPath(env))
	if err != nil {
		errs = append(errs, err)
	}
	res.Events = kit.FilterSince(env, kit.OpenCodeEvents(id, rows, func(r kit.OpenCodeRow) bool {
		return r.ProviderID != "opencode-go"
	}))

	if key := env.APIKey(); key != "" {
		acct, limits, err := fetchConsole(ctx, env, consoleBase, key)
		if err != nil {
			errs = append(errs, err)
		} else {
			res.Accounts = append(res.Accounts, acct)
			res.Limits = append(res.Limits, limits...)
		}
	}
	return res, errors.Join(errs...)
}
