package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/safehttp"
)

// window is one normalised quota window (CodexBar RateWindow).
type window struct {
	UsedPercent   float64
	WindowMinutes int
	ResetsAt      *time.Time
}

type limitSet struct {
	ID        string // limit_id / limit_name slug; "" or "codex" = main Codex limit
	Name      string
	Primary   *window
	Secondary *window
}

type rateSnapshot struct {
	At        time.Time
	Plan      string
	Sets      []limitSet
	Credits   *float64 // remaining balance when has_credits && !unlimited
	Unlimited bool
}

/* ───────── from logs: event_msg/token_count.rate_limits ───────── */

type logWindow struct {
	UsedPercent     *float64 `json:"used_percent"`
	WindowMinutes   *float64 `json:"window_minutes"`
	ResetsAt        *float64 `json:"resets_at"`
	ResetsInSeconds *float64 `json:"resets_in_seconds"`
}

type logRateLimits struct {
	LimitID   string     `json:"limit_id"`
	LimitName *string    `json:"limit_name"`
	Primary   *logWindow `json:"primary"`
	Secondary *logWindow `json:"secondary"`
	Credits   *struct {
		HasCredits bool            `json:"has_credits"`
		Unlimited  bool            `json:"unlimited"`
		Balance    json.RawMessage `json:"balance"`
	} `json:"credits"`
	PlanType *string `json:"plan_type"`
}

func (w *logWindow) toWindow(eventAt time.Time) *window {
	if w == nil || w.UsedPercent == nil {
		return nil
	}
	out := &window{UsedPercent: *w.UsedPercent}
	if w.WindowMinutes != nil {
		out.WindowMinutes = int(*w.WindowMinutes)
	}
	switch {
	case w.ResetsAt != nil && *w.ResetsAt > 0:
		t := unixAuto(*w.ResetsAt)
		out.ResetsAt = &t
	case w.ResetsInSeconds != nil && !eventAt.IsZero():
		t := eventAt.Add(time.Duration(*w.ResetsInSeconds * float64(time.Second))).UTC()
		out.ResetsAt = &t
	}
	return out
}

func unixAuto(v float64) time.Time {
	if v > 1e12 { // milliseconds
		return time.UnixMilli(int64(v)).UTC()
	}
	return time.Unix(int64(v), 0).UTC()
}

func parseBalance(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f, true
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

var mRateLimits = []byte(`"rate_limits"`)

// latestLogRateLimits scans the tails of the most recently modified rollouts for the newest
// token_count event carrying a rate_limits block (one per limit_id).
func latestLogRateLimits(files []string) *rateSnapshot {
	type fm struct {
		path string
		mod  time.Time
	}
	var list []fm
	for _, p := range files {
		if st, err := os.Stat(p); err == nil {
			list = append(list, fm{p, st.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	if len(list) > 4 {
		list = list[:4]
	}
	latest := map[string]struct {
		at time.Time
		rl logRateLimits
	}{}
	for _, f := range list {
		scanRateLimitTail(f.path, 4<<20, func(at time.Time, rl logRateLimits) {
			id := strings.ToLower(strings.TrimSpace(rl.LimitID))
			if cur, ok := latest[id]; !ok || at.After(cur.at) {
				latest[id] = struct {
					at time.Time
					rl logRateLimits
				}{at, rl}
			}
		})
	}
	if len(latest) == 0 {
		return nil
	}
	snap := &rateSnapshot{}
	ids := make([]string, 0, len(latest))
	for id := range latest {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		e := latest[id]
		if e.at.After(snap.At) {
			snap.At = e.at
		}
		name := ""
		if e.rl.LimitName != nil {
			name = *e.rl.LimitName
		}
		set := limitSet{ID: id, Name: name, Primary: e.rl.Primary.toWindow(e.at), Secondary: e.rl.Secondary.toWindow(e.at)}
		snap.Sets = append(snap.Sets, set)
		if isMainLimit(id) || snap.Plan == "" {
			if e.rl.PlanType != nil && *e.rl.PlanType != "" {
				snap.Plan = *e.rl.PlanType
			}
			if c := e.rl.Credits; c != nil && isMainLimit(id) {
				snap.Unlimited = c.Unlimited
				if b, ok := parseBalance(c.Balance); ok && c.HasCredits && !c.Unlimited {
					snap.Credits = &b
				}
			}
		}
	}
	return snap
}

func scanRateLimitTail(path string, maxTail int64, fn func(time.Time, logRateLimits)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	var r io.Reader = f
	skipFirst := false
	if st.Size() > maxTail {
		if _, err := f.Seek(st.Size()-maxTail, io.SeekStart); err != nil {
			return
		}
		skipFirst = true
	}
	br := bufio.NewReaderSize(r, 256<<10)
	for {
		line, err := readLine(br)
		if skipFirst {
			skipFirst = false
		} else if len(line) > 0 && bytes.Contains(line, mRateLimits) && bytes.Contains(line, mTokenCount) {
			var rl struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Payload   struct {
					Type       string         `json:"type"`
					RateLimits *logRateLimits `json:"rate_limits"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &rl) == nil && rl.Type == "event_msg" && rl.Payload.Type == "token_count" && rl.Payload.RateLimits != nil {
				if at := parseTime(rl.Timestamp); !at.IsZero() {
					fn(at, *rl.Payload.RateLimits)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

/* ───────── from the ChatGPT backend: GET <base>/wham/usage ───────── */

type whamWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	ResetAt            *float64 `json:"reset_at"`
	ResetAfterSeconds  *float64 `json:"reset_after_seconds"`
	LimitWindowSeconds *float64 `json:"limit_window_seconds"`
}

type whamRateLimit struct {
	Primary   *whamWindow `json:"primary_window"`
	Secondary *whamWindow `json:"secondary_window"`
}

type whamUsage struct {
	PlanType  string         `json:"plan_type"`
	RateLimit *whamRateLimit `json:"rate_limit"`
	Credits   *struct {
		HasCredits bool            `json:"has_credits"`
		Unlimited  bool            `json:"unlimited"`
		Balance    json.RawMessage `json:"balance"`
	} `json:"credits"`
	Additional []struct {
		LimitName      string         `json:"limit_name"`
		MeteredFeature string         `json:"metered_feature"`
		RateLimit      *whamRateLimit `json:"rate_limit"`
	} `json:"additional_rate_limits"`
}

func (w *whamWindow) toWindow(now time.Time) *window {
	if w == nil || w.UsedPercent == nil {
		return nil
	}
	out := &window{UsedPercent: *w.UsedPercent}
	if w.LimitWindowSeconds != nil {
		out.WindowMinutes = int(*w.LimitWindowSeconds / 60)
	}
	switch {
	case w.ResetAt != nil && *w.ResetAt > 0:
		t := unixAuto(*w.ResetAt)
		out.ResetsAt = &t
	case w.ResetAfterSeconds != nil && *w.ResetAfterSeconds > 0:
		t := now.Add(time.Duration(*w.ResetAfterSeconds) * time.Second).UTC()
		out.ResetsAt = &t
	}
	return out
}

func parseWham(b []byte, now time.Time) (*rateSnapshot, error) {
	var u whamUsage
	if err := json.Unmarshal(b, &u); err != nil {
		return nil, err
	}
	snap := &rateSnapshot{At: now, Plan: u.PlanType}
	if u.RateLimit != nil {
		snap.Sets = append(snap.Sets, limitSet{ID: "codex", Primary: u.RateLimit.Primary.toWindow(now), Secondary: u.RateLimit.Secondary.toWindow(now)})
	}
	for _, a := range u.Additional {
		if a.RateLimit == nil {
			continue
		}
		id := a.MeteredFeature
		if id == "" {
			id = a.LimitName
		}
		snap.Sets = append(snap.Sets, limitSet{ID: id, Name: a.LimitName, Primary: a.RateLimit.Primary.toWindow(now), Secondary: a.RateLimit.Secondary.toWindow(now)})
	}
	if c := u.Credits; c != nil {
		snap.Unlimited = c.Unlimited
		if bal, ok := parseBalance(c.Balance); ok && c.HasCredits && !c.Unlimited {
			snap.Credits = &bal
		}
	}
	return snap, nil
}

var reBaseURL = regexp.MustCompile(`^\s*chatgpt_base_url\s*=\s*["']([^"']+)["']`)

func chatGPTUsageURL(codexHome string) string {
	base := "https://chatgpt.com/backend-api/"
	if b, err := os.ReadFile(filepath.Join(codexHome, "config.toml")); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(ln), "#") {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(ln), "[") {
				break // only top-level keys
			}
			if m := reBaseURL.FindStringSubmatch(ln); m != nil {
				base = m[1]
				break
			}
		}
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://chatgpt.com/backend-api"
	}
	if (strings.HasPrefix(base, "https://chatgpt.com") || strings.HasPrefix(base, "https://chat.openai.com")) && !strings.Contains(base, "/backend-api") {
		base += "/backend-api"
	}
	if strings.Contains(base, "/backend-api") {
		return base + "/wham/usage"
	}
	return base + "/api/codex/usage"
}

func fetchWham(ctx context.Context, client *http.Client, url, accessToken, accountID string, now time.Time) (*rateSnapshot, error) {
	// chatgpt_base_url comes from ~/.codex/config.toml; the OAuth bearer may only go
	// to OpenAI's own hosts (or an exact loopback host for a local proxy).
	if err := safehttp.CheckVendorURL(url, "chatgpt.com", "openai.com"); err != nil {
		return nil, fmt.Errorf("usage url: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-Id", accountID)
	}
	client = safehttp.Client(client) // ChatGPT-Account-Id is forwarded across hosts by net/http
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("codex usage endpoint: HTTP %d", resp.StatusCode)
	}
	return parseWham(body, now)
}

/* ───────── snapshot → core.Limit ───────── */

func isMainLimit(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	return id == "" || id == "codex"
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(reSlug.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

func role(w *window) string {
	switch w.WindowMinutes {
	case 300:
		return "session"
	case 10080:
		return "weekly"
	}
	return ""
}

func durationLabel(min int) string {
	switch {
	case min <= 0:
		return ""
	case min%10080 == 0:
		if min == 10080 {
			return "Weekly"
		}
		return fmt.Sprintf("%d-week", min/10080)
	case min%1440 == 0:
		return fmt.Sprintf("%d-day", min/1440)
	case min%60 == 0:
		return fmt.Sprintf("%d-hour", min/60)
	}
	return fmt.Sprintf("%d-minute", min)
}

func (s *rateSnapshot) limits(accountKey string, now time.Time) []core.Limit {
	if s == nil {
		return nil
	}
	var out []core.Limit
	for _, set := range s.Sets {
		prefix, labelPrefix := "", ""
		if !isMainLimit(set.ID) {
			prefix = slug(set.ID) + "_"
			labelPrefix = set.Name
			if labelPrefix == "" {
				labelPrefix = set.ID
			}
			labelPrefix += " "
		}
		used := map[string]bool{}
		for i, w := range []*window{set.Primary, set.Secondary} {
			if w == nil {
				continue
			}
			name := role(w)
			if name == "" || used[name] {
				name = []string{"primary", "secondary"}[i]
			}
			used[name] = true
			label := durationLabel(w.WindowMinutes)
			switch name {
			case "session":
				label = "5-hour session"
			case "weekly":
				label = "Weekly"
			}
			if label == "" {
				label = name
			}
			pct := w.UsedPercent
			resets := w.ResetsAt
			if resets != nil && resets.Before(now) {
				// The window rolled over since this reading (log data can be old).
				pct, resets = 0, nil
			}
			out = append(out, core.Limit{
				Provider:    providerID,
				AccountKey:  accountKey,
				Window:      prefix + name,
				Label:       strings.TrimSpace(labelPrefix + label),
				UsedPercent: core.F64(pct),
				Unit:        "percent",
				ResetsAt:    resets,
			})
		}
	}
	if s.Credits != nil {
		out = append(out, core.Limit{
			Provider:   providerID,
			AccountKey: accountKey,
			Window:     "credits",
			Label:      "Credits remaining",
			Limit:      core.F64(*s.Credits),
			Unit:       "credits",
		})
	}
	return out
}
