package amp

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
)

const amount = `([0-9][0-9,]*(?:\.[0-9]+)?)`

var (
	ansiRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	identityRe = regexp.MustCompile(`(?im)^\s*Signed in as\s+([^\s(]+)(?:\s+\(([^\r\n)]+)\))?\s*$`)
	freeRe     = regexp.MustCompile(`(?im)^\s*Amp Free:\s*\$?` + amount + `\s*/\s*\$?` + amount + `\s+remaining(?:\s*\(replenishes\s*\+\$?` + amount + `\s*/\s*hour\))?`)
	freePctRe  = regexp.MustCompile(`(?im)^\s*Amp Free:\s*` + amount + `\s*%\s+remaining`)
	subSuffix  = `\s*` + amount + `\s*%\s+other\s+usage\s+and\s+` + amount + `\s*%\s+orb\s+usage\s+remaining\s*-\s*resets\s+upon\s+renewal\s+in\s+([0-9][0-9,]*)\s+(days?|months?)(?:\s+-\s+https?://\S+)?\s*$`
	subRes     = []*regexp.Regexp{
		regexp.MustCompile(`(?im)^\s*Subscription\s+(.+?):` + subSuffix),
		regexp.MustCompile(`(?im)^\s*Amp\s+(.+?)\s+Subscription:` + subSuffix),
	}
	tierRe      = regexp.MustCompile(`(?im)^\s*Amp\s+([^\r\n]+?)\s+Tier:\s*agent\s+usage\s+\$` + amount + `\s+of\s+\$` + amount + `\s+remaining\b([^\r\n]*?)resets\s+upon\s+renewal\s+in\s+([0-9][0-9,]*)\s+(days?|months?)\b`)
	orbRe       = regexp.MustCompile(`(?i)\borb\s+usage\s+` + amount + `h\s+of\s+` + amount + `h\s+a1\.small\s+orb\s+hours\s+remaining\b`)
	periodRe    = regexp.MustCompile(`\bperiod\s+(\d{4}-\d{2}-\d{2})\s+to\s+(\d{4}-\d{2}-\d{2})\b`)
	creditsRe   = regexp.MustCompile(`(?im)^\s*Individual credits:\s*\$?` + amount + `\s+remaining`)
	workspaceRe = regexp.MustCompile(`(?im)^\s*Workspace\s+(.+?):\s*\$?` + amount + `\s+remaining`)
)

type workspace struct {
	name      string
	remaining float64
}

type snapshot struct {
	email, org string

	hasFree                bool
	freeQuota, freeUsed    float64
	freeIsPercent          bool
	freeHourly             float64
	freeResets             *time.Time
	plan                   string
	agentUsedPct           *float64
	agentRemaining, agentL *float64
	orbUsedPct             *float64
	orbRemaining, orbLimit *float64
	subResets              *time.Time
	credits                *float64
	workspaces             []workspace
}

func num(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), 64)
	return f, err == nil
}

func renewal(value, unit string, now time.Time) *time.Time {
	n, err := strconv.Atoi(strings.ReplaceAll(value, ",", ""))
	if err != nil || n < 0 || n > 10000 {
		return nil
	}
	var t time.Time
	if strings.HasPrefix(strings.ToLower(unit), "month") {
		t = now.AddDate(0, n, 0)
	} else {
		t = now.Add(time.Duration(n) * 24 * time.Hour)
	}
	return &t
}

// nextFreeReset: Amp Free resets daily at 8:00 PM America/New_York.
func nextFreeReset(now time.Time) *time.Time {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil
	}
	n := now.In(loc)
	r := time.Date(n.Year(), n.Month(), n.Day(), 20, 0, 0, 0, loc)
	if !r.After(n) {
		r = r.AddDate(0, 0, 1)
	}
	u := r.UTC()
	return &u
}

func looksSignedOut(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "sign in") || strings.Contains(l, "log in") || strings.Contains(l, "login")
}

func parseDisplayText(raw string, now time.Time) (*snapshot, error) {
	text := strings.ReplaceAll(ansiRe.ReplaceAllString(raw, ""), "**", "")
	s := &snapshot{}
	if m := identityRe.FindStringSubmatch(text); m != nil {
		s.email, s.org = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	} else if looksSignedOut(text) {
		return nil, errors.New("amp: not signed in")
	}
	if m := freeRe.FindStringSubmatch(text); m != nil {
		rem, ok1 := num(m[1])
		quota, ok2 := num(m[2])
		if ok1 && ok2 {
			s.hasFree, s.freeQuota = true, quota
			s.freeUsed = quota - rem
			if s.freeUsed < 0 {
				s.freeUsed = 0
			}
			s.freeHourly, _ = num(m[3])
		}
	} else if m := freePctRe.FindStringSubmatch(text); m != nil {
		if rem, ok := num(m[1]); ok {
			s.hasFree, s.freeIsPercent, s.freeQuota = true, true, 100
			s.freeUsed = 100 - kit.ClampPct(rem)
			s.freeResets = nextFreeReset(now)
		}
	}
	if m := tierRe.FindStringSubmatch(text); m != nil {
		rem, ok1 := num(m[2])
		limit, ok2 := num(m[3])
		if ok1 && ok2 && limit > 0 {
			s.plan = strings.TrimSpace(m[1])
			used := kit.ClampPct((limit - rem) / limit * 100)
			s.agentUsedPct, s.agentRemaining, s.agentL = &used, &rem, &limit
			if p := periodRe.FindStringSubmatch(m[4]); p != nil {
				if end, err := time.Parse("2006-01-02", p[2]); err == nil {
					s.subResets = &end
				}
			}
			if s.subResets == nil {
				s.subResets = renewal(m[5], m[6], now)
			}
			if o := orbRe.FindStringSubmatch(m[4]); o != nil {
				orem, ok1 := num(o[1])
				olim, ok2 := num(o[2])
				if ok1 && ok2 && olim > 0 {
					p := kit.ClampPct((olim - orem) / olim * 100)
					s.orbUsedPct, s.orbRemaining, s.orbLimit = &p, &orem, &olim
				}
			}
		}
	} else {
		for _, re := range subRes {
			m := re.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			other, ok1 := num(m[2])
			orb, ok2 := num(m[3])
			if !ok1 || !ok2 {
				continue
			}
			s.plan = strings.TrimSpace(m[1])
			a := 100 - kit.ClampPct(other)
			o := 100 - kit.ClampPct(orb)
			s.agentUsedPct, s.orbUsedPct = &a, &o
			s.subResets = renewal(m[4], m[5], now)
			break
		}
	}
	if m := creditsRe.FindStringSubmatch(text); m != nil {
		if v, ok := num(m[1]); ok {
			s.credits = &v
		}
	}
	for _, m := range workspaceRe.FindAllStringSubmatch(text, -1) {
		if v, ok := num(m[2]); ok && strings.TrimSpace(m[1]) != "" {
			s.workspaces = append(s.workspaces, workspace{strings.TrimSpace(m[1]), v})
		}
	}
	if !s.hasFree && s.agentUsedPct == nil && s.credits == nil && len(s.workspaces) == 0 {
		return nil, errors.New("amp: missing usage data in display text")
	}
	return s, nil
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func (s *snapshot) result() *core.Result {
	ak := core.AccountKey(s.email)
	acct := core.Account{Provider: id, AccountKey: ak, Label: s.email, BillingMode: core.BillingUnknown}
	var limits []core.Limit
	if s.hasFree {
		if s.freeIsPercent {
			limits = append(limits, kit.PercentLimit(id, ak, "daily", "Amp Free (daily)", s.freeUsed, s.freeResets))
		} else {
			limits = append(limits, kit.AmountLimit(id, ak, "daily", "Amp Free", s.freeUsed, s.freeQuota, "usd", nil))
		}
		acct.BillingMode = core.BillingFree
		acct.PlanName = "Amp Free"
	}
	if s.agentUsedPct != nil {
		l := kit.PercentLimit(id, ak, "monthly", "Agent usage (monthly)", *s.agentUsedPct, s.subResets)
		if s.agentRemaining != nil && s.agentL != nil {
			used := *s.agentL - *s.agentRemaining
			if used < 0 {
				used = 0
			}
			l.Used, l.Limit, l.Unit = core.F64(used), core.F64(*s.agentL), "usd"
		}
		limits = append(limits, l)
		acct.BillingMode = core.BillingSubscription
		acct.PlanName = "Amp " + s.plan
	}
	if s.orbUsedPct != nil {
		l := kit.PercentLimit(id, ak, "monthly_orb", "Orb usage (monthly)", *s.orbUsedPct, s.subResets)
		if s.orbRemaining != nil && s.orbLimit != nil {
			l.Used, l.Limit, l.Unit = core.F64(*s.orbLimit-*s.orbRemaining), core.F64(*s.orbLimit), "hours"
		}
		limits = append(limits, l)
	}
	if s.credits != nil {
		limits = append(limits, kit.BalanceLimit(id, ak, "credits", "Individual credits", *s.credits, "usd"))
		if acct.BillingMode == core.BillingUnknown || acct.BillingMode == core.BillingFree && *s.credits > 0 {
			acct.BillingMode = core.BillingAPI
		}
	}
	for _, w := range s.workspaces {
		limits = append(limits, kit.BalanceLimit(id, ak, "credits_ws_"+slug(w.name), "Workspace "+w.name+" credits", w.remaining, "usd"))
	}
	return &core.Result{Accounts: []core.Account{acct}, Limits: limits}
}
