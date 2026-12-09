package cursor

import (
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

// UsageSummary mirrors GET /api/usage-summary (cents for money fields).
type UsageSummary struct {
	BillingCycleStart string           `json:"billingCycleStart"`
	BillingCycleEnd   string           `json:"billingCycleEnd"`
	MembershipType    string           `json:"membershipType"`
	LimitType         string           `json:"limitType"`
	IsUnlimited       bool             `json:"isUnlimited"`
	IndividualUsage   *individualUsage `json:"individualUsage"`
	TeamUsage         *struct {
		OnDemand *centsUsage `json:"onDemand"`
		Pooled   *centsUsage `json:"pooled"`
	} `json:"teamUsage"`
}

type individualUsage struct {
	Plan     *planUsage  `json:"plan"`
	OnDemand *centsUsage `json:"onDemand"`
	Overall  *centsUsage `json:"overall"`
}

type planUsage struct {
	Used             *float64 `json:"used"`
	Limit            *float64 `json:"limit"`
	AutoPercentUsed  *float64 `json:"autoPercentUsed"`
	APIPercentUsed   *float64 `json:"apiPercentUsed"`
	TotalPercentUsed *float64 `json:"totalPercentUsed"`
}

type centsUsage struct {
	Enabled *bool    `json:"enabled"`
	Used    *float64 `json:"used"`
	Limit   *float64 `json:"limit"`
}

func (s *UsageSummary) unified() bool {
	return strings.HasPrefix(strings.ToLower(s.MembershipType), "unified_") && strings.EqualFold(s.LimitType, "user")
}

// LegacyUsage mirrors GET /api/usage?user=ID (request-based plans).
type LegacyUsage struct {
	GPT4 *struct {
		NumRequests      *float64 `json:"numRequests"`
		NumRequestsTotal *float64 `json:"numRequestsTotal"`
		MaxRequestUsage  *float64 `json:"maxRequestUsage"`
	} `json:"gpt-4"`
	StartOfMonth string `json:"startOfMonth"`
}

// UnifiedUsage mirrors GET /api/dashboard/v2/usage-status?scope=user.
type UnifiedUsage struct {
	Availability string `json:"availability"`
	MonthlyUsage *struct {
		UsedCents   float64 `json:"usedCents"`
		LimitCents  float64 `json:"limitCents"`
		PeriodStart string  `json:"periodStart"`
		ResetsAt    string  `json:"resetsAt"`
	} `json:"monthlyUsage"`
}

var planNames = map[string]string{
	"enterprise": "Enterprise", "express": "Start", "free": "Free", "free_trial": "Pro Trial",
	"hobby": "Hobby", "pro": "Pro", "pro_student": "Pro", "pro_plus": "Pro+", "team": "Team",
	"ultra": "Ultra", "business": "Business",
}

// Public list prices (USD/month) where known.
var planPrices = map[string]float64{
	"pro": 20, "pro_plus": 60, "ultra": 200, "team": 40, "business": 40,
}

func planFor(membership string) (string, *float64) {
	m := strings.ToLower(strings.TrimSpace(membership))
	if m == "" {
		return "", nil
	}
	name, ok := planNames[m]
	if !ok {
		name = idekit.TitleCase(strings.TrimPrefix(m, "unified_"))
	}
	return "Cursor " + name, idekit.Price(planPrices[strings.TrimPrefix(m, "unified_")])
}

func f(p *float64) (float64, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}

// summaryLimits maps the usage summary to limit windows (port of parseUsageSummary).
func summaryLimits(b *idekit.Builder, s *UsageSummary, legacy *LegacyUsage, unified *UnifiedUsage, now time.Time) {
	reset := idekit.TimeP(s.BillingCycleEnd)

	// Legacy request-based plan takes precedence for the primary window.
	if legacy != nil && legacy.GPT4 != nil {
		if max, ok := f(legacy.GPT4.MaxRequestUsage); ok && max > 0 {
			used, ok := f(legacy.GPT4.NumRequestsTotal)
			if !ok {
				used, _ = f(legacy.GPT4.NumRequests)
			}
			b.Amount("monthly", "Requests", "requests", used, max, reset)
			addOnDemand(b, s, unified, now)
			return
		}
	}

	iu := s.IndividualUsage
	var autoP, apiP *float64
	planPct := 0.0
	usedUSD, limitUSD := 0.0, 0.0
	havePlan := false
	if iu != nil && iu.Plan != nil {
		p := iu.Plan
		autoP, apiP = p.AutoPercentUsed, p.APIPercentUsed
		used, _ := f(p.Used)
		limit, _ := f(p.Limit)
		switch {
		case p.TotalPercentUsed != nil:
			planPct = *p.TotalPercentUsed
		case autoP != nil && apiP != nil:
			planPct = (*autoP + *apiP) / 2
		case apiP != nil:
			planPct = *apiP
		case autoP != nil:
			planPct = *autoP
		case limit > 0:
			planPct = used / limit * 100
		}
		if used > 0 || limit > 0 {
			usedUSD, limitUSD, havePlan = used/100, limit/100, true
		}
	}
	if !havePlan && iu != nil && iu.Overall != nil {
		used, _ := f(iu.Overall.Used)
		if limit, ok := f(iu.Overall.Limit); ok {
			usedUSD, limitUSD, havePlan = used/100, limit/100, true
			if limit > 0 && planPct == 0 {
				planPct = used / limit * 100
			}
		}
	}
	if !havePlan && s.TeamUsage != nil && s.TeamUsage.Pooled != nil {
		used, _ := f(s.TeamUsage.Pooled.Used)
		if limit, ok := f(s.TeamUsage.Pooled.Limit); ok {
			usedUSD, limitUSD, havePlan = used/100, limit/100, true
			if limit > 0 && planPct == 0 {
				planPct = used / limit * 100
			}
		}
	}

	l := idekit.PctLimit(id, b.AccountKey, "monthly", "Included usage", planPct, reset)
	if havePlan && limitUSD > 0 {
		l.Used, l.Limit, l.Unit = core.F64(usedUSD), core.F64(limitUSD), "usd"
	}
	b.R.Limits = append(b.R.Limits, l)
	if autoP != nil {
		b.Pct("monthly_auto", "Auto + Composer", *autoP, reset)
	}
	if apiP != nil {
		b.Pct("monthly_api", "API models", *apiP, reset)
	}
	addOnDemand(b, s, unified, now)
}

func addOnDemand(b *idekit.Builder, s *UsageSummary, unified *UnifiedUsage, now time.Time) {
	reset := idekit.TimeP(s.BillingCycleEnd)
	if unified != nil && unified.Availability == "available" && unified.MonthlyUsage != nil {
		m := unified.MonthlyUsage
		start, end := idekit.ParseTime(m.PeriodStart), idekit.ParseTime(m.ResetsAt)
		if !start.IsZero() && !end.IsZero() && !now.Before(start) && now.Before(end) && m.UsedCents >= 0 {
			b.Amount("on_demand", "On-demand spend", "usd", m.UsedCents/100, m.LimitCents/100, idekit.TimePtr(end))
			return
		}
	}
	if s.IndividualUsage != nil && s.IndividualUsage.OnDemand != nil {
		od := s.IndividualUsage.OnDemand
		used, _ := f(od.Used)
		limit, hasLimit := f(od.Limit)
		if used > 0 || (hasLimit && limit > 0) {
			b.Amount("on_demand", "On-demand spend", "usd", used/100, limit/100, reset)
			return
		}
	}
	if s.TeamUsage != nil && s.TeamUsage.OnDemand != nil {
		od := s.TeamUsage.OnDemand
		used, _ := f(od.Used)
		limit, hasLimit := f(od.Limit)
		if used > 0 || (hasLimit && limit > 0) {
			b.Amount("team_on_demand", "Team on-demand spend", "usd", used/100, limit/100, reset)
		}
	}
}
