package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

// usageURL is the Claude OAuth usage endpoint used by CodexBar (ClaudeOAuthUsageFetcher).
var usageURL = "https://api.anthropic.com/api/oauth/usage"

const (
	oauthBetaHeader      = "oauth-2025-04-20"
	fallbackClaudeVer    = "2.1.0"
	keychainService      = "Claude Code-credentials"
	defaultRateLimitWait = 5 * time.Minute
)

type oauthCreds struct {
	AccessToken      string
	ExpiresAt        time.Time // zero = unknown
	Scopes           []string
	SubscriptionType string
	RateLimitTier    string
}

type credsFile struct {
	ClaudeAiOauth *struct {
		AccessToken      string   `json:"accessToken"`
		ExpiresAt        *float64 `json:"expiresAt"` // epoch ms
		Scopes           []string `json:"scopes"`
		SubscriptionType string   `json:"subscriptionType"`
		RateLimitTier    string   `json:"rateLimitTier"`
	} `json:"claudeAiOauth"`
}

func parseCreds(data []byte) (*oauthCreds, error) {
	var f credsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errors.New("credentials: invalid JSON")
	}
	if f.ClaudeAiOauth == nil {
		return nil, errors.New("credentials: no claudeAiOauth entry (MCP-only or signed out)")
	}
	o := f.ClaudeAiOauth
	c := &oauthCreds{
		AccessToken:      strings.TrimSpace(o.AccessToken),
		Scopes:           o.Scopes,
		SubscriptionType: o.SubscriptionType,
		RateLimitTier:    o.RateLimitTier,
	}
	if c.AccessToken == "" {
		return nil, errors.New("credentials: empty access token")
	}
	if o.ExpiresAt != nil && *o.ExpiresAt > 0 {
		c.ExpiresAt = time.UnixMilli(int64(*o.ExpiresAt))
	}
	return c, nil
}

// credentialPaths mirrors ClaudeConfigPaths.credentialsURL.
func credentialPaths(home string, opts map[string]string) []string {
	var out []string
	if d := strings.TrimSpace(getenv("CLAUDE_SECURESTORAGE_CONFIG_DIR")); filepath.IsAbs(d) {
		out = append(out, filepath.Join(d, ".credentials.json"))
	}
	for _, d := range configDirs(home, opts) {
		out = append(out, filepath.Join(d, ".credentials.json"))
	}
	return append(out, filepath.Join(home, ".claude", ".credentials.json"))
}

// keychainRead is swappable in tests. It must never be called unless allowed (see loadCreds).
var keychainRead = func(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", keychainService, "-w").Output()
}

// loadCreds reads the OAuth credentials read-only: the credentials file first; on macOS the
// Keychain item only when running interactively or the user explicitly opted in for this
// provider with `tally providers set claude keychain=1` (documented in
// docs/providers/anthropic.md: macOS keeps Claude Code's token only in the Keychain).
// That opt-in is deliberate consent: the daemon may then show the one-time SecurityAgent
// prompt, which the user answers with "Always Allow". Without it the daemon never touches
// the Keychain (SPEC invariant). Unlike idekit.KeychainAllowed — which is interactive-only
// and has no daemon opt-in — this is the single per-provider exception; merely enabling the
// provider (runtime.ExplicitOption) is NOT treated as Keychain consent.
func loadCreds(ctx context.Context, env *core.Env) (*oauthCreds, string, error) {
	var lastErr error
	for _, p := range credentialPaths(env.Home, env.Options) {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		c, err := parseCreds(data)
		if err == nil {
			return c, "file", nil
		}
		lastErr = err
	}
	if env.OS == "darwin" && (env.Interactive || env.Options["keychain"] == "1") {
		data, err := keychainRead(ctx)
		if err != nil {
			return nil, "", errors.New("keychain: Claude Code credentials not readable")
		}
		c, err := parseCreds([]byte(strings.TrimSpace(string(data))))
		if err != nil {
			return nil, "", err
		}
		return c, "keychain", nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", nil
}

// Per-process 429 backoff (the daemon lives across sync cycles).
var (
	rlMu         sync.Mutex
	blockedUntil time.Time
)

type usageWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

type usageResponse struct {
	FiveHour       *usageWindow `json:"five_hour"`
	SevenDay       *usageWindow `json:"seven_day"`
	SevenDayOpus   *usageWindow `json:"seven_day_opus"`
	SevenDaySonnet *usageWindow `json:"seven_day_sonnet"`
	ExtraUsage     *struct {
		IsEnabled    *bool    `json:"is_enabled"`
		MonthlyLimit *float64 `json:"monthly_limit"` // cents
		UsedCredits  *float64 `json:"used_credits"`  // cents
		Utilization  *float64 `json:"utilization"`
		Currency     *string  `json:"currency"`
	} `json:"extra_usage"`
	Limits []struct {
		Kind     string          `json:"kind"`
		Group    string          `json:"group"`
		Percent  json.RawMessage `json:"percent"`
		ResetsAt *string         `json:"resets_at"`
		Scope    *struct {
			Model *struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
			} `json:"model"`
		} `json:"scope"`
	} `json:"limits"`
}

var routineKeys = []string{"seven_day_routines", "seven_day_claude_routines", "claude_routines", "routines", "routine", "seven_day_cowork", "cowork"}

// fetchLimits calls the OAuth usage endpoint. Read-only: the token is never refreshed.
func fetchLimits(ctx context.Context, env *core.Env, creds *oauthCreds, accountKey, version string) ([]core.Limit, error) {
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	if !creds.ExpiresAt.IsZero() && now.After(creds.ExpiresAt.Add(-30*time.Second)) {
		return nil, errors.New("OAuth token expired; run `claude` to refresh it (tally never refreshes tokens)")
	}
	if len(creds.Scopes) > 0 && !contains(creds.Scopes, "user:profile") {
		return nil, errors.New("OAuth token lacks user:profile scope; plan limits unavailable")
	}
	rlMu.Lock()
	until := blockedUntil
	rlMu.Unlock()
	if now.Before(until) {
		return nil, fmt.Errorf("usage endpoint rate limited; retrying after %s", until.Format(time.RFC3339))
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, usageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+creds.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-beta", oauthBetaHeader)
	req.Header.Set("User-Agent", "claude-code/"+version)
	client := safehttp.Client(env.HTTP) // never follow credentialed redirects off-host
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("usage request failed: %w", scrubErr(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errors.New("usage endpoint: unauthorized (token expired or revoked; run `claude` to re-authenticate)")
	case http.StatusTooManyRequests:
		wait := retryAfter(resp.Header.Get("Retry-After"), now)
		rlMu.Lock()
		blockedUntil = now.Add(wait)
		rlMu.Unlock()
		return nil, fmt.Errorf("usage endpoint rate limited (429); backing off %s", wait)
	default:
		if resp.StatusCode == http.StatusForbidden && strings.Contains(string(body), "user:profile") {
			return nil, errors.New("OAuth token lacks user:profile scope; plan limits unavailable")
		}
		return nil, fmt.Errorf("usage endpoint: HTTP %d", resp.StatusCode)
	}
	rlMu.Lock()
	blockedUntil = time.Time{}
	rlMu.Unlock()
	return parseUsage(body, accountKey)
}

func scrubErr(err error) error {
	// url.Error includes the URL only (no token), but keep messages short.
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return ue.Unwrap()
	}
	return err
}

func retryAfter(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if h == "" {
		return defaultRateLimitWait
	}
	if s, err := strconv.Atoi(h); err == nil && s >= 0 {
		d := time.Duration(s) * time.Second
		if d < time.Minute {
			d = time.Minute
		}
		return d
	}
	if t, err := http.ParseTime(h); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return defaultRateLimitWait
}

func parseUsage(body []byte, accountKey string) ([]core.Limit, error) {
	var u usageResponse
	if err := json.Unmarshal(body, &u); err != nil {
		return nil, errors.New("usage endpoint: invalid JSON")
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(body, &raw)

	var out []core.Limit
	seen := map[string]bool{}
	add := func(window, label string, w *usageWindow) {
		if w == nil || w.Utilization == nil || seen[window] {
			return
		}
		seen[window] = true
		out = append(out, core.Limit{
			Provider: providerID, AccountKey: accountKey, Window: window, Label: label,
			UsedPercent: core.F64(*w.Utilization), Unit: "percent", ResetsAt: parseTime(w.ResetsAt),
		})
	}
	add("session", "5-hour session", u.FiveHour)
	add("weekly", "Weekly (all models)", u.SevenDay)
	add("weekly_opus", "Weekly (Opus)", u.SevenDayOpus)
	add("weekly_sonnet", "Weekly (Sonnet)", u.SevenDaySonnet)
	for _, k := range routineKeys {
		if r, ok := raw[k]; ok {
			var w usageWindow
			if json.Unmarshal(r, &w) == nil && w.Utilization != nil {
				add("routines", "Daily Routines", &w)
				break
			}
		}
	}
	// Newer shape: limits[] with model-scoped weekly windows (generic "All models" stays in weekly).
	for _, l := range u.Limits {
		if l.Kind != "weekly_scoped" || l.Group != "weekly" || l.Scope == nil || l.Scope.Model == nil {
			continue
		}
		var pct float64
		if json.Unmarshal(l.Percent, &pct) != nil {
			continue // missing, boolean or string percents are ignored (CodexBar)
		}
		name := strings.TrimSpace(l.Scope.Model.DisplayName)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(l.Scope.Model.ID)
		if id == "" {
			id = name
		}
		slug := slugify(id)
		if slug == "" || slugify(name) == "all-models" || slug == "all-models" || strings.HasSuffix(slug, "-all-models") {
			continue
		}
		window := "weekly_" + slug
		if s := slugify(name); s == "opus" || s == "sonnet" {
			window = "weekly_" + s
		}
		add(window, "Weekly ("+name+" only)", &usageWindow{Utilization: &pct, ResetsAt: l.ResetsAt})
	}
	if e := u.ExtraUsage; e != nil && e.IsEnabled != nil && *e.IsEnabled && e.UsedCredits != nil && e.MonthlyLimit != nil {
		used, limit := *e.UsedCredits/100, *e.MonthlyLimit/100 // OAuth extra usage is in cents
		var pct *float64
		if e.Utilization != nil {
			pct = core.F64(*e.Utilization)
		} else if limit > 0 {
			pct = core.F64(used / limit * 100)
		}
		out = append(out, core.Limit{
			Provider: providerID, AccountKey: accountKey, Window: "extra_usage", Label: "Extra usage (monthly)",
			UsedPercent: pct, Used: core.F64(used), Limit: core.F64(limit), Unit: "usd",
		})
	}
	return out, nil
}

func parseTime(s *string) *time.Time {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*s))
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

var reNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	return strings.Trim(reNonAlnum.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

var reSemver = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func claudeVersion(c *claudeConfig) string {
	if c != nil && reSemver.MatchString(strings.TrimSpace(c.LastReleaseNotesSeen)) {
		return strings.TrimSpace(c.LastReleaseNotesSeen)
	}
	return fallbackClaudeVer
}
