// Package clinepass reports ClinePass five-hour / weekly / monthly subscription
// limits from GET https://api.cline.bot/api/v1/users/me/plan/usage-limits.
// Credential order: `tally keys set clinepass` / CLINE_API_KEY / CLINEPASS_API_KEY,
// then the `cline auth` session in ~/.cline/data/settings/providers.json (read-only).
// Port of CodexBar Providers/ClinePass + Resources/Plugins/clinepass.js.
package clinepass

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "clinepass"

var apiURL = "https://api.cline.bot/api/v1/users/me/plan/usage-limits"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "ClinePass",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			EnvKeys:     []string{"CLINE_API_KEY", "CLINEPASS_API_KEY"},
			DefaultOn:   true,
			Description: "ClinePass 5-hour, weekly and monthly subscription limits",
			Docs:        "Uses the `cline auth` session (~/.cline/data/settings/providers.json) or `tally keys set clinepass` / CLINE_API_KEY",
		},
		DetectFn: func(env *core.Env) bool {
			if idekit.HasKey(env) {
				return true
			}
			tok, _ := fileCredential(env)
			return tok != ""
		},
		CollectFn: collect,
	})
}

func providersFile(env *core.Env) string {
	expand := func(v string) string {
		if v == "~" {
			return idekit.Home(env)
		}
		if strings.HasPrefix(v, "~/") {
			return filepath.Join(idekit.Home(env), v[2:])
		}
		return v
	}
	if v := strings.TrimSpace(os.Getenv("CLINE_PROVIDER_SETTINGS_PATH")); v != "" {
		return expand(v)
	}
	dir := ""
	if v := strings.TrimSpace(os.Getenv("CLINE_DATA_DIR")); v != "" {
		dir = expand(v)
	} else {
		base := filepath.Join(idekit.Home(env), ".cline")
		if v := strings.TrimSpace(os.Getenv("CLINE_DIR")); v != "" {
			base = expand(v)
		}
		dir = filepath.Join(base, "data")
	}
	return filepath.Join(dir, "settings", "providers.json")
}

// parseProvidersFile mirrors Cline's getApiKey: auth.accessToken (workos: bearer), then apiKey, then auth.apiKey.
func parseProvidersFile(data []byte) (token string, oauth bool) {
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return "", false
	}
	settings := idekit.Obj(idekit.Get(root, "providers", "cline", "settings"))
	if settings == nil {
		return "", false
	}
	auth := idekit.Obj(settings["auth"])
	if at := idekit.Str(auth["accessToken"]); at != "" {
		if !strings.HasPrefix(at, "workos:") {
			at = "workos:" + at
		}
		return at, true
	}
	if k := idekit.FirstStr(settings, "apiKey"); k != "" {
		return k, false
	}
	return idekit.Str(auth["apiKey"]), false
}

func fileCredential(env *core.Env) (string, bool) {
	data, err := os.ReadFile(providersFile(env))
	if err != nil {
		return "", false
	}
	return parseProvidersFile(data)
}

// fileExpiry returns providers.cline.settings.auth.expiresAt (zero when absent).
func fileExpiry(env *core.Env) time.Time {
	data, err := os.ReadFile(providersFile(env))
	if err != nil {
		return time.Time{}
	}
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return time.Time{}
	}
	return idekit.ParseTime(idekit.Get(root, "providers", "cline", "settings", "auth", "expiresAt"))
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	tok, oauth := idekit.Key(env), false
	if tok == "" {
		tok, oauth = fileCredential(env)
		if oauth {
			if exp := fileExpiry(env); !exp.IsZero() && exp.Before(idekit.Now(env)) {
				return nil, idekit.Errf(id, "Cline browser session expired; run `cline auth` again")
			}
		}
	}
	if tok == "" {
		return nil, idekit.Errf(id, "%v (run `cline auth` or `tally keys set clinepass`)", idekit.ErrNoCredential)
	}
	var root map[string]any
	err := idekit.JSON(ctx, env, idekit.Request{URL: apiURL, Header: map[string]string{"Authorization": idekit.Bearer(tok)}}, &root)
	if err != nil {
		if idekit.IsUnauthorized(err) && oauth {
			return nil, idekit.Errf(id, "Cline session rejected; run `cline auth` again")
		}
		return nil, idekit.Errf(id, "%v", err)
	}
	return parse(root)
}

func parse(root map[string]any) (*core.Result, error) {
	if !idekit.Bool(root["success"]) {
		return nil, idekit.Errf(id, "response success was not true")
	}
	limits := idekit.Arr(idekit.Get(root, "data", "limits"))
	if limits == nil {
		return nil, idekit.Errf(id, "data.limits must be an array")
	}
	b := idekit.NewBuilder(id).Account("", "", "ClinePass", core.BillingSubscription, nil)
	labels := map[string][2]string{
		"five_hour": {"session", "5-hour"},
		"weekly":    {"weekly", "Weekly"},
		"monthly":   {"monthly", "Monthly"},
	}
	for _, l := range limits {
		m := idekit.Obj(l)
		lab, ok := labels[idekit.Str(m["type"])]
		if !ok {
			continue
		}
		pct, ok := idekit.Num(m["percentUsed"])
		if !ok {
			return nil, idekit.Errf(id, "percentUsed must be a number")
		}
		b.Pct(lab[0], lab[1], pct, idekit.TimeP(m["resetsAt"]))
	}
	return b.Result(), nil
}
