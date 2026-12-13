// Package opencodego implements the "opencodego" provider: OpenCode Go subscription usage.
//
//   - Local logs: `opencode-go` assistant rows from the OpenCode databases
//     (~/.local/share/opencode/opencode.db plus each T3 Code OpenCode instance's private
//     data home; recorded cost is authoritative).
//   - Limits: GET https://opencode.ai/inference/go/v1/usage (rolling 5h / weekly / monthly,
//     with each meter's status and reset time) using the Go API key the OpenCode CLI already
//     stored (credential table or auth.json "opencode-go"), an active unexpired OpenCode
//     OAuth login, or OPENCODE_API_KEY / `tally keys set opencodego`.
//
// Prices for the API-equivalent cost come from GET /inference/go/v1/models (public, live),
// falling back to the embedded pricing table for models it doesn't list. Each live price
// is journaled with the time it was first seen (opencodego-prices.json in the state dir),
// and usage is priced at the rate in effect when it happened: a catalog price change
// applies to usage from then on, never to rows already counted. The usage and
// models endpoints are the documented OpenCode Go endpoints (opencode.ai/docs/console/go
// § Endpoints). The key normally lives in OpenCode's own store; nothing extra needs to be
// configured in Tally.
package opencodego

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const id = "opencodego"

// OpenCode Go API (official base: https://opencode.ai/inference/go).
const baseURL = "https://opencode.ai/inference/go"

var (
	usageURL  = baseURL + "/v1/usage"
	modelsURL = baseURL + "/v1/models"
)

type provider struct{}

func init() { core.Register(provider{}) }

func (provider) Info() core.Info {
	return core.Info{
		ID:          id,
		Name:        "OpenCode Go",
		Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth, core.KindAPIKey},
		EnvKeys:     []string{"OPENCODE_API_KEY"},
		DefaultOn:   true,
		Description: "OpenCode Go usage from local OpenCode history (live model prices) + 5h/weekly/monthly quota",
		Docs:        "Reads opencode-go rows in the OpenCode databases (the default data home and each T3 Code OpenCode instance; t3=off skips them); cost from the live Go model catalog; quota via the OpenCode CLI's stored Go key/login or OPENCODE_API_KEY",
	}
}

func dbPaths(env *core.Env) []string {
	if p := strings.TrimSpace(env.Options["db_path"]); p != "" {
		return []string{kit.ExpandHome(env.Home, p)}
	}
	t3 := !strings.EqualFold(strings.TrimSpace(env.Options["t3"]), "off")
	return kit.OpenCodeDBPaths(env.Home, "OPENCODE_DB", t3)
}

// authPaths are the legacy OpenCode auth.json stores, one per scanned data home.
func authPaths(env *core.Env) []string {
	paths := []string{filepath.Join(kit.DataHome(env.Home), "opencode", "auth.json")}
	if strings.TrimSpace(env.Options["db_path"]) == "" &&
		!strings.EqualFold(strings.TrimSpace(env.Options["t3"]), "off") {
		for _, dir := range kit.T3OpenCodeDataHomes(env.Home) {
			paths = append(paths, filepath.Join(dir, "opencode", "auth.json"))
		}
	}
	return paths
}

func (provider) Detect(env *core.Env) bool {
	if env.APIKey() != "" {
		return true
	}
	// Only claim detection when there is Go evidence: a Go key in auth.json, an active Go
	// credential, or opencode-go rows in the local history (bounded quick query).
	if legacyToken(env) != "" {
		return true
	}
	for _, p := range dbPaths(env) {
		if kit.OpenCodeHasGo(p) {
			return true
		}
	}
	return false
}

func (provider) Collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	res := &core.Result{}
	var errs []error
	var rows []kit.OpenCodeRow
	for _, p := range dbPaths(env) {
		r, err := kit.ScanOpenCodeDB(ctx, p)
		if err != nil {
			errs = append(errs, err)
		}
		rows = append(rows, r...)
	}
	var prices *pricing.Journal
	for _, r := range rows {
		if r.ProviderID == "opencode-go" {
			// The Go model catalog is public and authoritative for these models; it also
			// covers new models before they reach the embedded pricing table.
			prices = livePrices(ctx, env)
			break
		}
	}
	res.Events = kit.FilterSince(env, kit.OpenCodeEventsPriced(id, rows, func(r kit.OpenCodeRow) bool {
		return r.ProviderID == "opencode-go"
	}, func(model string, at time.Time) (pricing.Price, bool) { return lookupPrice(prices, model, at) }))

	token, explicit := resolveToken(ctx, env)
	if token != "" {
		limits, err := fetchUsage(ctx, env, usageURL, token)
		switch {
		case err == nil && len(limits) > 0:
			res.Limits = limits
			res.Accounts = []core.Account{{Provider: id, PlanName: "OpenCode Go", BillingMode: core.BillingSubscription}}
		case err != nil && (explicit || len(res.Events) > 0):
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

// resolveToken: configured key first, then the CLI's own credential store. Never refreshes.
func resolveToken(ctx context.Context, env *core.Env) (string, bool) {
	if k := strings.TrimSpace(env.APIKey()); k != "" {
		return k, true
	}
	hasTable := false
	for _, p := range dbPaths(env) {
		creds, ok := kit.ReadOpenCodeCredentials(ctx, p, "opencode-go", "opencode")
		if !ok {
			continue
		}
		hasTable = true
		for _, c := range creds {
			if c.Integration == "opencode" && c.Type != "oauth" {
				continue
			}
			if t := c.Token(env.Now); t != "" {
				return t, false
			}
		}
	}
	if hasTable {
		// An existing v2 credential table means legacy auth.json entries are stale.
		return "", false
	}
	return legacyToken(env), false
}

func legacyToken(env *core.Env) string {
	for _, p := range authPaths(env) {
		var auth map[string]map[string]any
		if kit.ReadJSON(p, &auth) != nil {
			continue
		}
		e := auth["opencode-go"]
		if e == nil || kit.Str(e["type"]) != "api" {
			continue
		}
		if k := kit.Str(e["key"]); k != "" {
			return k
		}
	}
	return ""
}

func fetchUsage(ctx context.Context, env *core.Env, url, token string) ([]core.Limit, error) {
	var body map[string]any
	err := kit.FetchJSON(ctx, env.HTTP, "GET", url, map[string]string{"Authorization": "Bearer " + token}, nil, &body)
	if err != nil {
		if kit.IsAuthError(err) {
			return nil, errors.New("opencodego: credentials rejected (log in again with `opencode auth login` or update the key)")
		}
		return nil, errors.New("opencodego: usage: " + err.Error())
	}
	return parseUsage(body, env), nil
}

func parseUsage(body map[string]any, env *core.Env) []core.Limit {
	usage := kit.Map(body["usage"])
	if usage == nil {
		return nil
	}
	// The public Go usage API reports percentages in 0…100 units.
	limits := kit.OpenCodeGoLimits(id, "", kit.Map(usage["rolling"]), kit.Map(usage["weekly"]), kit.Map(usage["monthly"]), env.Now, false)
	// Each meter also carries status ("ok" or "rate-limited"); surface the latter.
	for i := range limits {
		var meter map[string]any
		switch limits[i].Window {
		case "session":
			meter = kit.Map(usage["rolling"])
		case "weekly":
			meter = kit.Map(usage["weekly"])
		case "monthly":
			meter = kit.Map(usage["monthly"])
		}
		if kit.Str(meter["status"]) == "rate-limited" && !strings.Contains(limits[i].Label, "rate-limited") {
			limits[i].Label += " · rate-limited"
		}
	}
	return limits
}

// priceMap holds live OpenCode Go model prices (USD per token) keyed by the model ids
// the CLI records, plus their canonical spellings.
type priceMap map[string]pricing.Price

const journalFile = id + "-prices.json"

// livePrices fetches the catalog and folds it into the persisted price journal. When
// the catalog is unreachable the journal still answers with the last prices seen, so a
// failed fetch can't flip a bucket to a different rate. Without a state dir (tests)
// the journal lives for this run only.
func livePrices(ctx context.Context, env *core.Env) *pricing.Journal {
	j := &pricing.Journal{}
	path := ""
	if env.StateDir != "" {
		path = filepath.Join(env.StateDir, journalFile)
		j = pricing.LoadJournal(path)
	}
	if live := fetchPrices(ctx, env); live != nil && j.Observe(env.Now, live) && path != "" {
		if err := j.Save(path); err != nil && env.Logf != nil {
			env.Logf("opencodego: saving price journal: %v", err)
		}
	}
	return j
}

// lookupPrice is the journaled price of model for usage at the given time.
func lookupPrice(j *pricing.Journal, model string, at time.Time) (pricing.Price, bool) {
	model = strings.ToLower(strings.TrimSpace(model))
	if j == nil || model == "" {
		return pricing.Price{}, false
	}
	for _, k := range []string{model, pricing.Canonical(model)} {
		if p, ok := j.PriceAt(k, at); ok {
			return p, true
		}
	}
	return pricing.Price{}, false
}

type goModelList struct {
	Data []struct {
		ID          string `json:"id"`
		CanonicalID string `json:"canonical_id"`
		Cost        struct {
			Text struct {
				Input struct {
					Price float64 `json:"price"`
					Cache struct {
						Read  json.RawMessage `json:"read"`
						Write json.RawMessage `json:"write"`
					} `json:"cache"`
				} `json:"input"`
				Output struct {
					Price float64 `json:"price"`
				} `json:"output"`
			} `json:"text"`
		} `json:"cost"`
	} `json:"data"`
}

// fetchPrices reads GET /inference/go/v1/models (public). Prices there are USD per 1M
// tokens; the table stores USD per token. On failure it returns nil and the caller
// keeps the prices already journaled (or the embedded pricing table when there are none).
func fetchPrices(ctx context.Context, env *core.Env) priceMap {
	var body goModelList
	if err := kit.FetchJSON(ctx, env.HTTP, "GET", modelsURL, nil, nil, &body); err != nil {
		if env.Logf != nil {
			env.Logf("opencodego: live model prices unavailable: %v", err)
		}
		return nil
	}
	m := priceMap{}
	prices := make([]pricing.Price, len(body.Data))
	for i, mod := range body.Data {
		p := pricing.Price{
			Input:  mod.Cost.Text.Input.Price / 1e6,
			Output: mod.Cost.Text.Output.Price / 1e6,
		}
		if v, ok := perMillion(mod.Cost.Text.Input.Cache.Read); ok {
			p.CacheRead = &v
		}
		if v, ok := perMillion(mod.Cost.Text.Input.Cache.Write); ok {
			p.CacheWrite = &v
		}
		prices[i] = p
		if k := strings.ToLower(strings.TrimSpace(mod.ID)); k != "" {
			m[k] = p
		}
	}
	// Canonical spellings only fill gaps so an exact id always wins.
	for i, mod := range body.Data {
		for _, k := range []string{mod.CanonicalID, pricing.Canonical(mod.CanonicalID)} {
			k = strings.ToLower(strings.TrimSpace(k))
			if k == "" {
				continue
			}
			if _, dup := m[k]; !dup {
				m[k] = prices[i]
			}
		}
	}
	return m
}

// perMillion converts a per-1M-token JSON number to USD per token. Tiered objects
// (e.g. cache-write by TTL) are ignored, falling back to the input rate.
func perMillion(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var v float64
	if json.Unmarshal(raw, &v) != nil {
		return 0, false
	}
	return v / 1e6, true
}
