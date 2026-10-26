package cliagentkit

import (
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

var (
	ocPercentKeys = []string{"usagePercent", "usedPercent", "percentUsed", "percent", "usage_percent", "used_percent"}
	ocResetInKeys = []string{"resetInSec", "resetInSeconds", "resetSeconds", "reset_sec", "reset_in_sec", "resetsInSec"}
	ocResetAtKeys = []string{"resetAt", "resetsAt", "reset_at", "resets_at", "nextReset", "next_reset"}
)

// OpenCodeWindow parses one OpenCode Go meter (API `usage.rolling` or Console `meters.fiveHour`).
// percentIsFraction: treat direct percentages ≤1 as fractions (dashboard JSON); the
// public Go usage API reports 0…100.
func OpenCodeWindow(m map[string]any, now time.Time, percentIsFraction bool) (pct float64, resets *time.Time, ok bool) {
	if m == nil {
		return 0, nil, false
	}
	p, direct := FirstFloat(m, ocPercentKeys...)
	if !direct {
		used, uok := FirstFloat(m, "used", "usage", "consumed", "count", "usedTokens", "usedMicroCents")
		limit, lok := FirstFloat(m, "limit", "total", "quota", "max", "cap", "tokenLimit", "limitMicroCents")
		if !uok || !lok || limit <= 0 {
			return 0, nil, false
		}
		p = used / limit * 100
	} else if percentIsFraction && p >= 0 && p <= 1 {
		p *= 100
	}
	if sec, ok := FirstFloat(m, ocResetInKeys...); ok && sec > 0 {
		t := now.Add(time.Duration(sec) * time.Second)
		resets = &t
	} else {
		for _, k := range ocResetAtKeys {
			if t, ok := ParseTime(m[k]); ok && t.After(now) {
				resets = &t
				break
			}
		}
	}
	return ClampPct(p), resets, true
}

// OpenCodeGoLimits maps rolling/weekly/monthly meters to limits.
func OpenCodeGoLimits(provider, account string, rolling, weekly, monthly map[string]any, now time.Time, percentIsFraction bool) []core.Limit {
	var out []core.Limit
	for _, w := range []struct {
		m             map[string]any
		window, label string
	}{
		{rolling, "session", "5-hour"},
		{weekly, "weekly", "Weekly"},
		{monthly, "monthly", "Monthly"},
	} {
		if p, r, ok := OpenCodeWindow(w.m, now, percentIsFraction); ok {
			out = append(out, PercentLimit(provider, account, w.window, w.label, p, r))
		}
	}
	return out
}
