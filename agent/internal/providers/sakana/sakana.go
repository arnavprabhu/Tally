// Package sakana ports CodexBar's Sakana AI provider (Resources/Plugins/sakana.js):
// 5-hour and weekly usage windows, plan name and pay-as-you-go credit balance
// scraped from console.sakana.ai/billing. Sakana has no API for this, so the
// console session Cookie header is stored with `tally keys set sakana`
// (CodexBar's SAKANA_COOKIE setting).
package sakana

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "sakana"

var billingURL = "https://console.sakana.ai/billing"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Sakana AI",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"SAKANA_COOKIE"},
			DefaultOn:   true,
			Description: "Sakana AI 5-hour / weekly usage and credit balance (console session cookie)",
			Docs:        "tally keys set sakana with a Cookie header copied from console.sakana.ai",
		},
		Fetch: fetch,
	})
}

var (
	pctRe     = regexp.MustCompile(`(?i)<p[^>]*>\s*([0-9]+(?:\.[0-9]+)?)% used\s*</p>`)
	resetRe   = regexp.MustCompile(`(?i)<p[^>]*>\s*Resets on ([^<]+?)\s*</p>`)
	boundRe   = regexp.MustCompile(`(?i)<p[^>]*>\s*(?:5-hour|Weekly)\s*</p>|<div[^>]*data-slot=(?:"card"|'card'|"card-title"|'card-title')[^>]*>`)
	planRe    = regexp.MustCompile(`(?i)<div[^>]*data-slot="card-title"[^>]*>[\s\S]*?<span>\s*([^<]+?)\s*</span>`)
	priceRe   = regexp.MustCompile(`(?i)<div[^>]*data-slot="card-title"[^>]*>[\s\S]*?<span>[^<]+</span>\s*<span[^>]*>\s*([^<]+?)\s*</span>`)
	balanceRe = regexp.MustCompile(`(?i)<h2[^>]*>\s*Credit balance\s*</h2>[\s\S]{0,900}?<p[^>]*tabular-nums[^"]*"[^>]*>\$?([0-9][0-9,]*(?:\.[0-9]+)?)</p>`)
	resetFmt  = regexp.MustCompile(`(?i)^(\w+) (\d{1,2}), (\d{4}) at (\d{1,2}):(\d{2}) (AM|PM)$`)
	moneyRe   = regexp.MustCompile(`\$?\s*([0-9]+(?:\.[0-9]+)?)`)
)

type window struct {
	pct    float64
	resets *time.Time
}

func parseWindow(html, label string) (*window, error) {
	re := regexp.MustCompile(`(?i)<p[^>]*>\s*` + regexp.QuoteMeta(label) + `\s*</p>`)
	loc := re.FindStringIndex(html)
	if loc == nil {
		return nil, nil
	}
	rest := html[loc[1]:]
	if b := boundRe.FindStringIndex(rest); b != nil {
		rest = rest[:b[0]]
	}
	if strings.TrimSpace(rest) == "" {
		return nil, nil
	}
	m := pctRe.FindStringSubmatch(rest)
	if m == nil {
		return nil, fmt.Errorf("sakana: invalid %s usage percentage", label)
	}
	pct, err := strconv.ParseFloat(m[1], 64)
	if err != nil || pct < 0 || pct > 100 {
		return nil, fmt.Errorf("sakana: invalid %s usage percentage", label)
	}
	w := &window{pct: pct}
	if rm := resetRe.FindStringSubmatch(rest); rm != nil {
		w.resets = parseReset(strings.TrimSpace(rm[1]))
	}
	return w, nil
}

// parseReset parses "October 27, 2026 at 3:05 PM" (treated as UTC, like CodexBar).
func parseReset(s string) *time.Time {
	m := resetFmt.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	t, err := time.Parse("January 2 2006 3:04 PM", fmt.Sprintf("%s %s %s %s:%s %s", m[1], m[2], m[3], m[4], m[5], strings.ToUpper(m[6])))
	if err != nil {
		return nil
	}
	return &t
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	cookie := apikit.NormalizeCookie(raw)
	if cookie == "" {
		return fmt.Errorf("sakana: configured value is not a Cookie header")
	}
	c := apikit.NewClient(env, "Sakana", map[string]string{
		"Accept":          "text/html,application/xhtml+xml",
		"Accept-Language": "en-US,en;q=0.9",
		"Cookie":          cookie,
		"User-Agent":      apikit.BrowserUA,
	})
	page := func(u string) (string, error) {
		resp, err := c.Do(ctx, apikit.Request{URL: u, NoRedirect: true})
		if err != nil {
			return "", err
		}
		if resp.Status == 401 || resp.Status == 403 || (resp.Status >= 300 && resp.Status < 400) {
			return "", fmt.Errorf("sakana: login required — copy a fresh console.sakana.ai Cookie header")
		}
		if !resp.OK() {
			return "", &apikit.StatusError{Name: "Sakana", Status: resp.Status}
		}
		return string(resp.Body), nil
	}
	html, err := page(billingURL)
	if err != nil {
		return err
	}
	five, err := parseWindow(html, "5-hour")
	if err != nil {
		return err
	}
	weekly, err := parseWindow(html, "Weekly")
	if err != nil {
		return err
	}
	if five == nil && weekly == nil {
		return fmt.Errorf("sakana: usage limit windows were not found on the billing page")
	}
	plan, price := "", 0.0
	if m := planRe.FindStringSubmatch(html); m != nil {
		plan = strings.TrimSpace(m[1])
	}
	if m := priceRe.FindStringSubmatch(html); m != nil {
		if pm := moneyRe.FindStringSubmatch(m[1]); pm != nil && strings.Contains(m[1], "$") {
			price, _ = strconv.ParseFloat(pm[1], 64)
		}
	}
	r.SetAccount("", "Sakana AI (web session)", plan, core.BillingSubscription)
	if price > 0 {
		r.SetPlan("", price)
	}
	if five != nil {
		r.Percent("session", "5-hour", five.pct, five.resets)
	}
	if weekly != nil {
		r.Percent("weekly", "Weekly", weekly.pct, weekly.resets)
	}
	if payg, err := page(billingURL + "?tab=payAsYouGo"); err == nil {
		if m := balanceRe.FindStringSubmatch(payg); m != nil {
			if v, ok := apikit.ParseMoney(m[1]); ok {
				r.Balance("credits", "Credit balance", v, "usd")
			}
		}
	}
	return nil
}
