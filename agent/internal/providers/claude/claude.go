// Package claude implements the "claude" provider: Claude Code JSONL transcripts (tokens,
// API-equivalent cost, project) + plan limits from the Claude OAuth usage endpoint.
package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          providerID,
		Name:        "Claude Code",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth},
		DefaultOn:   true,
		Description: "Claude Code token usage from local transcripts + Claude plan limits",
		Docs:        "Reads ~/.claude/projects/**/*.jsonl (and CLAUDE_CONFIG_DIR, ~/.config/claude, Claude Desktop sessions); limits via the Claude Code OAuth login",
	}
}

func (provider) Detect(env *core.Env) bool {
	cands := []string{
		filepath.Join(env.Home, ".claude", "projects"),
		filepath.Join(env.Home, ".config", "claude", "projects"),
		filepath.Join(env.Home, ".claude.json"),
	}
	for _, d := range configDirs(env.Home, env.Options) {
		cands = append(cands, filepath.Join(d, "projects"))
	}
	for _, p := range cands {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	logf := env.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	opts := env.Options
	if opts == nil {
		opts = map[string]string{}
	}
	res := &core.Result{}
	var errs []error

	cfg, _ := readClaudeConfig(env.Home, opts)

	// Credentials (needed for limits; also refine the plan). Never refreshed.
	var creds *oauthCreds
	limitsOn := opts["limits"] != "0"
	if limitsOn {
		c, _, err := loadCreds(ctx, env)
		if err != nil {
			logf("claude: plan limits skipped: %v", err)
		} else if c == nil {
			logf("claude: plan limits skipped: no Claude Code OAuth credentials file (macOS keychain read only in interactive `tally sync` or with option keychain=1)")
		} else {
			creds = c
		}
	}

	acct, haveAcct := buildAccount(cfg, creds)
	if haveAcct {
		res.Accounts = append(res.Accounts, acct)
	}

	// Local transcripts.
	known := knownProjectDirs(cfg)
	files := listJSONL(projectRoots(env.Home, env.OS, opts))
	sinceUnix := int64(0)
	if !env.Since.IsZero() {
		sinceUnix = env.Since.Unix()
	}
	parsed := 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			errs = append(errs, fmt.Errorf("claude: scan interrupted after %d/%d files: %w", parsed, len(files), err))
			break
		}
		if f.mtime < sinceUnix {
			continue // nothing in an untouched file can be newer than Since
		}
		path := f.path
		parse := func() ([]core.UsageEvent, error) { return parseFile(path, known) }
		var evs []core.UsageEvent
		var err error
		if env.Cache != nil {
			evs, err = env.Cache.Events(path, parse)
		} else {
			evs, err = parse()
		}
		parsed++
		if err != nil {
			logf("claude: failed to read a transcript: %v", pathless(err))
		}
		for _, ev := range evs {
			if !env.Since.IsZero() && ev.Time.Before(env.Since) {
				continue
			}
			ev.AccountKey = acct.AccountKey
			res.Events = append(res.Events, ev)
		}
	}

	// Plan limits.
	if creds != nil {
		limits, err := fetchLimits(ctx, env, creds, acct.AccountKey, claudeVersion(cfg))
		if err != nil {
			logf("claude: plan limits skipped: %v", err)
		}
		res.Limits = append(res.Limits, limits...)
	}
	return res, errors.Join(errs...)
}

// pathless strips the file path from *os.PathError so logs never contain full paths.
func pathless(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	return err
}
