// Package augment reports Augment Code credits (used / remaining / monthly limit).
// Sources: the Auggie CLI (`auggie account status`, which owns its own login) when it is
// installed, otherwise app.augmentcode.com /api/credits + /api/subscription with a
// session Cookie header from `tally keys set augment`.
// Port of CodexBar Providers/Augment.
package augment

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "augment"

var (
	webBase = "https://app.augmentcode.com"
	findCLI = func(env *core.Env) string { return idekit.FindBinary(idekit.Home(env), "auggie", "AUGGIE_CLI_PATH") }
	runCLI  = func(ctx context.Context, bin string) (string, error) {
		return idekit.RunCommand(ctx, 15*time.Second, bin, []string{"account", "status"})
	}
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Augment",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			DefaultOn:   true,
			Description: "Augment Code credits and plan",
			Docs:        "Uses `auggie account status` when the Auggie CLI is logged in; else `tally keys set augment` with an app.augmentcode.com Cookie header",
		},
		DetectFn:  func(env *core.Env) bool { return idekit.HasKey(env) || findCLI(env) != "" },
		CollectFn: collect,
	})
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	if raw := idekit.Key(env); raw == "" {
		bin := findCLI(env)
		if bin == "" {
			return nil, idekit.Errf(id, "%v (install/login the Auggie CLI or `tally keys set augment`)", idekit.ErrNoCredential)
		}
		out, err := runCLI(ctx, bin)
		if err == nil {
			var snap *snapshot
			if snap, err = parseCLI(out); err == nil {
				return snap.result(), nil
			}
		}
		return nil, idekit.Errf(id, "auggie: %v", err)
	}
	cookie := idekit.CookieHeader(idekit.Key(env), "_session")
	h := map[string]string{"Cookie": cookie}
	var credits map[string]any
	if err := idekit.JSON(ctx, env, idekit.Request{URL: webBase + "/api/credits", Header: h}, &credits); err != nil {
		return nil, idekit.Errf(id, "%v", err)
	}
	var sub map[string]any
	_ = idekit.JSON(ctx, env, idekit.Request{URL: webBase + "/api/subscription", Header: h}, &sub)
	return parseWeb(credits, sub).result(), nil
}

type snapshot struct {
	remaining, used, limit *float64
	cycleEnd               *time.Time
	email, plan            string
}

func (s *snapshot) result() *core.Result {
	b := idekit.NewBuilder(id).Account(s.email, s.email, s.plan, core.BillingSubscription, nil)
	switch {
	case s.limit != nil && *s.limit > 0:
		used := 0.0
		if s.used != nil {
			used = *s.used
		} else if s.remaining != nil {
			used = *s.limit - *s.remaining
		}
		b.Amount("monthly", "Credits", "credits", used, *s.limit, s.cycleEnd)
	case s.remaining != nil:
		b.Balance("credits", "Credits remaining", "credits", *s.remaining, s.cycleEnd)
	}
	return b.Result()
}

func ptr(v float64, ok bool) *float64 {
	if !ok {
		return nil
	}
	return &v
}

func parseWeb(credits, sub map[string]any) *snapshot {
	rem, okR := idekit.Num(credits["usageUnitsRemaining"])
	used, okU := idekit.Num(credits["usageUnitsConsumedThisBillingCycle"])
	s := &snapshot{remaining: ptr(rem, okR), used: ptr(used, okU)}
	if avail, ok := idekit.Num(credits["usageUnitsAvailable"]); ok && avail > 0 {
		s.limit = &avail
	} else if okR && okU {
		s.limit = ptr(rem+used, true)
	}
	s.cycleEnd = idekit.TimeP(sub["billingPeriodEnd"])
	s.email = idekit.Str(sub["email"])
	s.plan = idekit.Str(sub["planName"])
	return s
}

var (
	perMonthRE  = regexp.MustCompile(`([\d,]+)\s+credits\s*/\s*month`)
	maxPlanRE   = regexp.MustCompile(`([\d,]+)\s+credits`)
	remainRE    = regexp.MustCompile(`([\d,]+)\s+credits\s+remaining`)
	remain2RE   = regexp.MustCompile(`([\d,]+)\s+remaining`)
	usedTotalRE = regexp.MustCompile(`([\d,]+)\s*/\s*([\d,]+)\s+credits used`)
	cycleEndRE  = regexp.MustCompile(`ends\s+(\d{1,2}/\d{1,2}/\d{4})`)
)

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return f
}

// parseCLI parses `auggie account status` output (port of AuggieCLIProbe.parse).
func parseCLI(out string) (*snapshot, error) {
	out = idekit.StripANSI(out)
	if strings.Contains(out, "Authentication failed") || strings.Contains(out, "auggie login") {
		return nil, idekit.Errf(id, "not authenticated; run `auggie login`")
	}
	var maxCredits, remaining, used, total *float64
	var cycleEnd *time.Time
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		if strings.Contains(l, "credits / month") || strings.Contains(l, "credits/month") {
			if m := perMonthRE.FindStringSubmatch(l); m != nil {
				v := atof(m[1])
				maxCredits = &v
				if total == nil {
					total = &v
				}
			}
		} else if strings.Contains(l, "Max Plan") && strings.Contains(l, "credits") && !strings.Contains(l, "remaining") {
			if m := maxPlanRE.FindStringSubmatch(l); m != nil {
				v := atof(m[1])
				maxCredits = &v
			}
		}
		if strings.Contains(l, "credits remaining") && !strings.Contains(l, "billing cycle") {
			if m := remainRE.FindStringSubmatch(l); m != nil {
				v := atof(m[1])
				remaining = &v
			}
		}
		if strings.Contains(l, "remaining") && strings.Contains(l, "credits used") {
			if m := remain2RE.FindStringSubmatch(l); m != nil {
				v := atof(m[1])
				remaining = &v
			}
			if m := usedTotalRE.FindStringSubmatch(l); m != nil {
				u, t := atof(m[1]), atof(m[2])
				used, total = &u, &t
			}
		}
		if strings.Contains(l, "billing cycle") && strings.Contains(l, "ends") {
			if m := cycleEndRE.FindStringSubmatch(l); m != nil {
				if t, err := time.ParseInLocation("1/2/2006", m[1], time.Local); err == nil {
					cycleEnd = &t
				}
			}
		}
	}
	if remaining == nil {
		return nil, idekit.Errf(id, "could not extract credits from auggie output")
	}
	if total == nil {
		total = maxCredits
	}
	if total == nil {
		return nil, idekit.Errf(id, "could not extract credit limit from auggie output")
	}
	s := &snapshot{remaining: remaining, used: used, limit: total, cycleEnd: cycleEnd}
	if maxCredits != nil {
		s.plan = strconv.FormatFloat(*maxCredits, 'f', -1, 64) + " credits/month"
	}
	return s, nil
}
