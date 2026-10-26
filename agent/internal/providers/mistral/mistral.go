// Package mistral ports CodexBar's Mistral provider (web session; manual cookie
// mode): per-model daily tokens and billed cost for the current UTC month from
// admin.mistral.ai/api/billing/v2/usage, plus the credit balance from
// /api/billing/credits. CodexBar normally imports admin.mistral.ai browser
// cookies; Tally (no browser-cookie access) uses a pasted Cookie header stored
// with `tally keys set mistral` — it must include an ory_session_* cookie.
package mistral

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "mistral"

var baseURL = "https://admin.mistral.ai"

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Mistral",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     nil, // CodexBar has no env var for the Mistral cookie
			DefaultOn:   true,
			Description: "Mistral per-model daily tokens/cost and credit balance (admin.mistral.ai session cookie)",
			Docs:        "tally keys set mistral with a Cookie header copied from an admin.mistral.ai request (needs ory_session_*; csrftoken recommended)",
		},
		Fetch: fetch,
	})
}

type entry struct {
	EventType          string `json:"event_type"`
	BillingMetric      string `json:"billing_metric"`
	BillingDisplayName string `json:"billing_display_name"`
	BillingGroup       string `json:"billing_group"`
	APIZone            string `json:"api_zone"`
	ServiceTier        string `json:"service_tier"`
	Timestamp          string `json:"timestamp"`
	Value              *int64 `json:"value"`
	ValuePaid          *int64 `json:"value_paid"`
}

type modelUsage struct {
	Input  []entry `json:"input"`
	Output []entry `json:"output"`
	Cached []entry `json:"cached"`
}

type category struct {
	Models map[string]modelUsage `json:"models"`
}

type price struct {
	EventType     string `json:"event_type"`
	BillingMetric string `json:"billing_metric"`
	BillingGroup  string `json:"billing_group"`
	APIZone       string `json:"api_zone"`
	ServiceTier   string `json:"service_tier"`
	Price         string `json:"price"`
}

type billing struct {
	Completion *category `json:"completion"`
	Chat       *category `json:"chat"`
	VibeCode   *struct {
		Completion *category `json:"completion"`
	} `json:"vibe_code"`
	OCR          *category `json:"ocr"`
	Connectors   *category `json:"connectors"`
	Audio        *category `json:"audio"`
	LibrariesAPI *struct {
		Pages  *category `json:"pages"`
		Tokens *category `json:"tokens"`
	} `json:"libraries_api"`
	FineTuning *struct {
		Training map[string]modelUsage `json:"training"`
		Storage  map[string]modelUsage `json:"storage"`
	} `json:"fine_tuning"`
	Currency string  `json:"currency"`
	Prices   []price `json:"prices"`
}

type priceKey struct{ event, metric, group, zone, tier string }

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	raw, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	cookie := apikit.NormalizeCookie(raw)
	hasOry := false
	for _, n := range apikit.CookieNames(cookie) {
		if strings.HasPrefix(strings.ToLower(n), "ory_session_") {
			hasOry = true
		}
	}
	if !hasOry {
		return fmt.Errorf("mistral: cookie header must include an ory_session_* cookie from admin.mistral.ai")
	}
	headers := map[string]string{
		"Accept":  "*/*",
		"Cookie":  cookie,
		"Origin":  baseURL,
		"Referer": baseURL + "/organization/usage",
	}
	if csrf := apikit.CookieValue(cookie, "csrftoken"); csrf != "" {
		headers["X-CSRFTOKEN"] = csrf
	}
	c := apikit.NewClient(env, "Mistral", headers)
	now := r.Now()
	// The cookie carries no stable account identity; use the unknown-account row.
	r.SetAccount("", "Mistral (web session)", "", core.BillingAPI)

	var b billing
	u := fmt.Sprintf("%s/api/billing/v2/usage?month=%d&year=%d", baseURL, int(now.Month()), now.Year())
	if err := c.GetJSON(ctx, u, nil, &b); err != nil {
		if apikit.IsStatus(err, 401, 403) {
			return fmt.Errorf("mistral: session cookie rejected — copy a fresh Cookie header from admin.mistral.ai")
		}
		return err
	}
	book(r, &b)

	var credits struct {
		WalletAmount        *float64 `json:"wallet_amount"`
		CreditNotesAmount   float64  `json:"credit_notes_amount"`
		OngoingUsageBalance float64  `json:"ongoing_usage_balance"`
		Currency            string   `json:"currency"`
	}
	if err := c.GetJSON(ctx, baseURL+"/api/billing/credits", map[string]string{"Referer": baseURL + "/organization/billing"}, &credits); err == nil && credits.WalletAmount != nil {
		avail := *credits.WalletAmount + credits.CreditNotesAmount - credits.OngoingUsageBalance
		r.BalanceMoney("credits", "Credit balance", avail, credits.Currency)
	}
	return nil
}

// book converts billing entries to daily per-model events (cost in USD).
func book(r *apikit.Result, b *billing) {
	prices := map[priceKey]float64{}
	for _, p := range b.Prices {
		v, ok := apikit.ParseMoney(p.Price)
		if !ok || p.BillingMetric == "" || p.BillingGroup == "" {
			continue
		}
		prices[priceKey{p.EventType, p.BillingMetric, p.BillingGroup, p.APIZone, p.ServiceTier}] = v
	}
	currency := strings.ToUpper(strings.TrimSpace(b.Currency))
	if currency == "" {
		currency = "EUR"
	}
	rate, ok := apikit.ToUSD(1, currency)
	if !ok {
		rate = 1
	}
	costOf := func(e entry) float64 {
		units := int64(0)
		if e.ValuePaid != nil {
			units = *e.ValuePaid
		} else if e.Value != nil {
			units = *e.Value
		}
		if e.BillingMetric == "" || e.BillingGroup == "" {
			return 0
		}
		p, ok := prices[priceKey{e.EventType, e.BillingMetric, e.BillingGroup, e.APIZone, e.ServiceTier}]
		if !ok {
			p = prices[priceKey{e.EventType, e.BillingMetric, e.BillingGroup, "", ""}]
		}
		return float64(units) * p * rate
	}
	consumed := func(e entry) int64 {
		if e.Value != nil {
			return *e.Value
		}
		if e.ValuePaid != nil {
			return *e.ValuePaid
		}
		return 0
	}
	type cat struct {
		models map[string]modelUsage
		tokens bool
	}
	var cats []cat
	add := func(c *category, tokens bool) {
		if c != nil {
			cats = append(cats, cat{c.Models, tokens})
		}
	}
	add(b.Completion, true)
	add(b.Chat, true)
	if b.VibeCode != nil {
		add(b.VibeCode.Completion, true)
	}
	add(b.OCR, false)
	add(b.Connectors, false)
	add(b.Audio, false)
	if b.LibrariesAPI != nil {
		add(b.LibrariesAPI.Pages, false)
		add(b.LibrariesAPI.Tokens, true)
	}
	if b.FineTuning != nil {
		cats = append(cats, cat{b.FineTuning.Training, false}, cat{b.FineTuning.Storage, false})
	}
	for _, c := range cats {
		for name, m := range c.models {
			lanes := []struct {
				entries []entry
				lane    int
			}{{m.Input, 0}, {m.Output, 1}, {m.Cached, 2}}
			for _, ln := range lanes {
				for _, e := range ln.entries {
					if len(strings.TrimSpace(e.Timestamp)) < 10 {
						continue
					}
					day, err := time.Parse("2006-01-02", strings.TrimSpace(e.Timestamp)[:10])
					if err != nil {
						continue
					}
					var tok core.Tokens
					if c.tokens {
						n := consumed(e)
						switch ln.lane {
						case 0:
							tok.Input = n
						case 1:
							tok.Output = n
						case 2:
							tok.CacheRead = n
						}
					}
					r.Event(displayName(name, e), day, tok, 0, costOf(e), core.SourceBillingAPI)
				}
			}
		}
	}
}

func displayName(raw string, e entry) string {
	if d := strings.TrimSpace(e.BillingDisplayName); d != "" {
		return d
	}
	if i := strings.Index(raw, "::"); i >= 0 {
		return raw[:i]
	}
	return raw
}
