// Package amp implements the "amp" provider (Sourcegraph Amp): Amp Free daily meter, monthly
// subscription pools and credit balances, parsed from the same display text CodexBar uses.
//
// Sources, in order: an Amp access token (AMP_API_KEY / `tally keys set amp`) →
// POST https://ampcode.com/api/internal?userDisplayBalanceInfo; the token the Amp CLI stored in
// ~/.local/share/amp/secrets.json; otherwise `amp usage` when the Amp CLI is installed
// (the CLI owns its login). No local token logs are read (Amp keeps threads server-side).
package amp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "amp"

var usageURL = "https://ampcode.com/api/internal?userDisplayBalanceInfo"

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Amp",
		Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
		EnvKeys:     []string{"AMP_API_KEY"},
		DefaultOn:   true,
		Description: "Amp Free daily usage, subscription pools and credit balances",
		Docs:        "Uses AMP_API_KEY / `tally keys set amp`, the Amp CLI's stored token, or `amp usage` when the Amp CLI is installed",
	}
}

func ampBinary(env *core.Env) string {
	return kit.LookPath("amp",
		filepath.Join(env.Home, ".amp", "bin"),
		filepath.Join(env.Home, ".local", "bin"),
		"/opt/homebrew/bin", "/usr/local/bin")
}

func secretsPath(env *core.Env) string {
	return filepath.Join(kit.DataHome(env.Home), "amp", "secrets.json")
}

// storedToken reads the Amp CLI's plaintext secret store ({"apiKey@https://ampcode.com/": "…"}).
func storedToken(env *core.Env) string {
	var m map[string]any
	if kit.ReadJSON(secretsPath(env), &m) != nil {
		return ""
	}
	for k, v := range m {
		if strings.HasPrefix(k, "apiKey") && strings.Contains(k, "ampcode.com") {
			if s := kit.Str(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func (provider) Detect(env *core.Env) bool {
	return env.APIKey() != "" || kit.Exists(secretsPath(env)) || ampBinary(env) != ""
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	var text string
	var err error
	token := strings.TrimSpace(env.APIKey())
	if token == "" {
		token = storedToken(env)
	}
	switch {
	case token != "":
		text, err = fetchDisplayText(ctx, env, usageURL, token)
	case ampBinary(env) != "":
		text, err = runCLI(ctx, ampBinary(env))
	default:
		return &core.Result{}, nil
	}
	if err != nil {
		return &core.Result{}, err
	}
	snap, err := parseDisplayText(text, env.Now)
	if err != nil {
		return &core.Result{}, err
	}
	return snap.result(), nil
}

func fetchDisplayText(ctx context.Context, env *core.Env, url, token string) (string, error) {
	var resp struct {
		OK     bool `json:"ok"`
		Result *struct {
			DisplayText string `json:"displayText"`
		} `json:"result"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	err := kit.FetchJSON(ctx, env.HTTP, "POST", url, map[string]string{"Authorization": "Bearer " + token},
		map[string]any{"method": "userDisplayBalanceInfo", "params": map[string]any{}}, &resp)
	if err != nil {
		if kit.IsAuthError(err) {
			return "", errors.New("amp: access token invalid or expired")
		}
		return "", errors.New("amp: usage: " + err.Error())
	}
	if !resp.OK {
		if resp.Error != nil && resp.Error.Code == "auth-required" {
			return "", errors.New("amp: access token invalid or expired")
		}
		return "", errors.New("amp: usage API returned an error")
	}
	if resp.Result == nil || resp.Result.DisplayText == "" {
		return "", errors.New("amp: missing usage display text")
	}
	return resp.Result.DisplayText, nil
}

func runCLI(ctx context.Context, bin string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "usage")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Stdin = nil
	out, err := cmd.Output()
	s := strings.TrimSpace(string(out))
	if s == "" {
		if ee, ok := err.(*exec.ExitError); ok {
			s = strings.TrimSpace(string(ee.Stderr))
		}
	}
	if s == "" {
		if err != nil {
			return "", errors.New("amp: `amp usage` failed")
		}
		return "", errors.New("amp: `amp usage` returned no data")
	}
	return s, nil
}
