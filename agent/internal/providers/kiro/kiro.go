// Package kiro implements the "kiro" provider: Kiro (AWS) monthly credit usage via the
// CodeWhisperer GetUsageLimits API, authenticated with the token kiro-cli already stored in
// its state database (~/Library/Application Support/kiro-cli/data.sqlite3, Linux:
// ~/.local/share/kiro-cli/data.sqlite3), opened read-only. The token is never refreshed:
// when it is expired, limits are skipped until kiro-cli runs again.
package kiro

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "kiro"

var profileEndpoints = map[string]string{
	"us-east-1":    "https://codewhisperer.us-east-1.amazonaws.com/",
	"eu-central-1": "https://q.eu-central-1.amazonaws.com/",
}

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "Kiro",
		Kinds:       []core.Kind{core.KindLocalAuth},
		DefaultOn:   true,
		Description: "Kiro monthly credits, bonus/overage usage",
		Docs:        "Uses the kiro-cli login stored in its data.sqlite3 (read-only; run kiro-cli to refresh an expired token)",
	}
}

func dbPath(env *core.Env) string {
	if v := strings.TrimSpace(env.Options["db_path"]); v != "" {
		return kit.ExpandHome(env.Home, v)
	}
	if v := strings.TrimSpace(os.Getenv("KIRO_DATA_DIR")); v != "" {
		return filepath.Join(kit.ExpandHome(env.Home, v), "data.sqlite3")
	}
	if env.OS == "darwin" || (env.OS == "" && runtime.GOOS == "darwin") {
		return filepath.Join(env.Home, "Library", "Application Support", "kiro-cli", "data.sqlite3")
	}
	return filepath.Join(kit.DataHome(env.Home), "kiro-cli", "data.sqlite3")
}

func (provider) Detect(env *core.Env) bool { return kit.Exists(dbPath(env)) }

type identity struct {
	accessToken string
	expires     time.Time
	profileARN  string
}

func readIdentity(ctx context.Context, path string) (identity, error) {
	db, err := kit.OpenReadOnly(path)
	if err != nil {
		return identity{}, err
	}
	defer db.Close()
	var id identity
	for _, key := range []string{"kirocli:odic:token", "kirocli:social:token"} {
		var v string
		if db.QueryRowContext(ctx, `SELECT value FROM auth_kv WHERE key = ?`, key).Scan(&v) != nil {
			continue
		}
		var tok map[string]any
		if json.Unmarshal([]byte(v), &tok) != nil {
			continue
		}
		if t := kit.Str(tok["access_token"]); t != "" {
			id.accessToken = t
			if e, ok := kit.ParseTime(tok["expires_at"]); ok {
				id.expires = e
			}
			break
		}
	}
	if id.accessToken == "" {
		return id, errors.New("kiro: no kiro-cli login found (run `kiro-cli login`)")
	}
	var pv string
	if db.QueryRowContext(ctx, `SELECT value FROM state WHERE key = 'api.codewhisperer.profile'`).Scan(&pv) == nil {
		var p map[string]any
		if json.Unmarshal([]byte(pv), &p) == nil {
			id.profileARN = kit.Str(p["arn"])
		}
	}
	if id.profileARN == "" {
		return id, errors.New("kiro: kiro-cli profile not found")
	}
	return id, nil
}

// endpointFor validates arn:aws:codewhisperer:<region>:<acct>:profile/<id>.
func endpointFor(arn string) (string, bool) {
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) != 6 || parts[0] != "arn" || parts[1] != "aws" || parts[2] != "codewhisperer" ||
		!strings.HasPrefix(parts[5], "profile/") || len(parts[5]) <= len("profile/") || strings.ContainsAny(arn, " \t\n") {
		return "", false
	}
	ep, ok := profileEndpoints[parts[3]]
	return ep, ok
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	ident, err := readIdentity(ctx, dbPath(env))
	if err != nil {
		return &core.Result{}, err
	}
	if !ident.expires.IsZero() && ident.expires.Before(env.Now) {
		kit.Logf(env, "kiro: kiro-cli access token expired; run kiro-cli once to refresh — skipping")
		return &core.Result{}, nil
	}
	ep, ok := endpointFor(ident.profileARN)
	if !ok {
		return &core.Result{}, errors.New("kiro: unsupported profile region")
	}
	return fetch(ctx, env, ep, ident)
}

func fetch(ctx context.Context, env *core.Env, endpoint string, ident identity) (*core.Result, error) {
	var resp map[string]any
	err := kit.FetchJSON(ctx, env.HTTP, "POST", endpoint, map[string]string{
		"Content-Type":  "application/x-amz-json-1.0",
		"X-Amz-Target":  "AmazonCodeWhispererService.GetUsageLimits",
		"Authorization": "Bearer " + ident.accessToken,
	}, map[string]any{"profileArn": ident.profileARN}, &resp)
	if err != nil {
		if kit.IsAuthError(err) {
			return &core.Result{}, errors.New("kiro: kiro-cli login rejected (run kiro-cli to sign in again)")
		}
		return &core.Result{}, errors.New("kiro: GetUsageLimits: " + err.Error())
	}
	return parse(resp)
}

func parse(resp map[string]any) (*core.Result, error) {
	list, _ := resp["usageBreakdownList"].([]any)
	var credit map[string]any
	n := 0
	for _, e := range list {
		m := kit.Map(e)
		if kit.Str(m["resourceType"]) == "CREDIT" {
			credit = m
			n++
		}
	}
	if credit == nil || n != 1 {
		return &core.Result{}, errors.New("kiro: no single credit balance in response")
	}
	limit, ok1 := kit.Float(credit["usageLimitWithPrecision"])
	total, ok2 := kit.Float(credit["currentUsageWithPrecision"])
	if !ok1 || !ok2 || limit < 0 || total < 0 {
		return &core.Result{}, errors.New("kiro: unusable credit counters")
	}
	overage, _ := kit.Float(credit["currentOveragesWithPrecision"])
	if overage < 0 || overage > total {
		overage = 0
	}
	planUsed := total - overage
	var resets *time.Time
	for _, v := range []any{credit["nextDateReset"], resp["nextDateReset"]} {
		if t, ok := kit.ParseTime(v); ok {
			resets = &t
			break
		}
	}
	email := kit.Str(kit.Get(resp, "userInfo", "email"))
	ak := core.AccountKey(email)
	acct := core.Account{Provider: id, AccountKey: ak, Label: email, BillingMode: core.BillingSubscription}
	if title := kit.Str(kit.Get(resp, "subscriptionInfo", "subscriptionTitle")); title != "" {
		acct.PlanName = title
		if strings.Contains(strings.ToUpper(title), "FREE") {
			acct.BillingMode = core.BillingFree
		}
	}
	limits := []core.Limit{kit.AmountLimit(id, ak, "monthly", "Monthly credits", planUsed, limit, "credits", resets)}
	if strings.EqualFold(kit.Str(kit.Get(resp, "overageConfiguration", "overageStatus")), "ENABLED") {
		if cap, ok := kit.Float(credit["overageCapWithPrecision"]); ok && cap > 0 {
			limits = append(limits, kit.AmountLimit(id, ak, "overage", "Overage credits", overage, cap, "credits", resets))
		}
	}
	return &core.Result{Accounts: []core.Account{acct}, Limits: limits}, nil
}
