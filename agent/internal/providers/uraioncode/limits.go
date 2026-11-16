package uraioncode

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

// rateSnapshot is UraionCode's chatgpt-ratelimits.json: the x-codex-* rate-limit headers of
// the last ChatGPT response, saved by uraion-core provider::chatgpt::credentials. It holds
// no credentials.
type rateSnapshot struct {
	Updated    int64 `json:"updated"`
	RateLimits struct {
		Primary   *rateWindow `json:"primary"`
		Secondary *rateWindow `json:"secondary"`
		Credits   *struct {
			HasCredits bool   `json:"hasCredits"`
			Unlimited  bool   `json:"unlimited"`
			Balance    string `json:"balance"`
		} `json:"credits"`
	} `json:"rateLimits"`
}

type rateWindow struct {
	UsedPercent   *float64 `json:"usedPercent"`
	WindowMinutes int      `json:"windowMinutes"`
	Label         string   `json:"label"`
	ResetsAt      int64    `json:"resetsAt"` // unix seconds
}

func readRateSnapshot(dir string) (rateSnapshot, bool) {
	var s rateSnapshot
	if err := kit.ReadJSON(filepath.Join(dir, "chatgpt-ratelimits.json"), &s); err != nil {
		return rateSnapshot{}, false
	}
	return s, s.RateLimits.Primary != nil || s.RateLimits.Secondary != nil || s.RateLimits.Credits != nil
}

func newest(snaps []rateSnapshot) (rateSnapshot, bool) {
	var best rateSnapshot
	ok := false
	for _, s := range snaps {
		if !ok || s.Updated > best.Updated {
			best, ok = s, true
		}
	}
	return best, ok
}

// wantChatGPTLimits: by default the windows are reported only when the Codex CLI is not
// signed in on this machine. When it is, Tally's codex provider reads the same ChatGPT plan
// live, and a second copy here would be a duplicate card.
func wantChatGPTLimits(env *core.Env) bool {
	switch strings.ToLower(strings.TrimSpace(env.Options["chatgpt_limits"])) {
	case "on", "true", "always":
		return true
	case "off", "false", "never":
		return false
	}
	codexHome := filepath.Join(env.Home, ".codex")
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		codexHome = kit.ExpandHome(env.Home, v)
	}
	return !kit.Exists(filepath.Join(codexHome, "auth.json"))
}

func (s rateSnapshot) limits(account string, now time.Time) []core.Limit {
	var out []core.Limit
	used := map[string]bool{}
	for i, w := range []*rateWindow{s.RateLimits.Primary, s.RateLimits.Secondary} {
		if w == nil || w.UsedPercent == nil {
			continue
		}
		window, label := windowName(w)
		if window == "" || used[window] {
			window = []string{"primary", "secondary"}[i]
		}
		used[window] = true
		if label == "" {
			label = window
		}
		pct := *w.UsedPercent
		var resets *time.Time
		if w.ResetsAt > 0 {
			t := time.Unix(w.ResetsAt, 0).UTC()
			resets = &t
		}
		if resets != nil && !now.IsZero() && resets.Before(now) {
			pct, resets = 0, nil // the window rolled over since the last ChatGPT turn
		}
		out = append(out, kit.PercentLimit(id, account, window, "ChatGPT "+label, pct, resets))
	}
	if c := s.RateLimits.Credits; c != nil && c.HasCredits && !c.Unlimited {
		if bal, err := strconv.ParseFloat(strings.TrimSpace(c.Balance), 64); err == nil && bal >= 0 {
			out = append(out, kit.BalanceLimit(id, account, "credits", "ChatGPT credits remaining", bal, "credits"))
		}
	}
	return out
}

func windowName(w *rateWindow) (string, string) {
	switch m := w.WindowMinutes; {
	case m == 300:
		return "session", "5-hour session"
	case m == 10080:
		return "weekly", "weekly"
	case m <= 0:
		return "", strings.TrimSpace(w.Label)
	case m%1440 == 0:
		return fmt.Sprintf("%dd", m/1440), fmt.Sprintf("%d-day", m/1440)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60), fmt.Sprintf("%d-hour", m/60)
	default:
		return fmt.Sprintf("%dm", m), fmt.Sprintf("%d-minute", m)
	}
}
