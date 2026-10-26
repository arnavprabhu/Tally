// Package fireworks ports CodexBar's Fireworks provider (Resources/Plugins/fireworks.js):
// rated spend from api.fireworks.ai/v1/accounts/{slug}/billing/summary. The
// account slug is auto-discovered from /v1/accounts when not configured. Tally
// queries today's and yesterday's summary (UTC) and books each as one daily
// billed-spend bucket.
package fireworks

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit"
)

const id = "fireworks"

var accountsURL = "https://api.fireworks.ai/v1/accounts"

var slugRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validSlug(s string) bool { return slugRe.MatchString(s) && s != "." && s != ".." && len(s) <= 256 }

func init() {
	apikit.Register(&apikit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Fireworks AI",
			Kinds:       apikit.APIKeyKinds,
			EnvKeys:     []string{"FIREWORKS_API_KEY", "FIREWORKS_KEY"},
			DefaultOn:   true,
			Description: "Fireworks AI daily billed spend",
			Docs:        "tally keys set fireworks; optional account_slug option / FIREWORKS_ACCOUNT_SLUG (auto-discovered when the key sees one account)",
		},
		Fetch: fetch,
	})
}

func fetch(ctx context.Context, env *core.Env, r *apikit.Result) error {
	key, err := apikit.RequireKey(env, id)
	if err != nil {
		return err
	}
	c := apikit.NewClient(env, "Fireworks", apikit.Bearer(key))
	slug := apikit.Setting(env, "account_slug", "FIREWORKS_ACCOUNT_SLUG")
	if slug != "" && !validSlug(slug) {
		return fmt.Errorf("fireworks: invalid account slug %q", slug)
	}
	if slug == "" {
		slugs, err := accounts(ctx, c)
		if err != nil {
			return err
		}
		switch len(slugs) {
		case 0:
			return fmt.Errorf("fireworks: no accounts are visible to this API key")
		case 1:
			slug = slugs[0]
		default:
			return fmt.Errorf("fireworks: key can access multiple accounts (%s) — set FIREWORKS_ACCOUNT_SLUG", strings.Join(slugs, ", "))
		}
	}
	r.SetAccount(id+":"+slug, slug, "", core.BillingAPI)
	today := apikit.DayStart(r.Now())
	for _, day := range []time.Time{today.AddDate(0, 0, -1), today} {
		end := day.AddDate(0, 0, 1)
		if end.After(r.Now()) {
			end = r.Now()
		}
		total, ok, err := summary(ctx, c, slug, day, end)
		if err != nil {
			return err
		}
		if ok {
			r.Event("", day, core.Tokens{}, 0, total, core.SourceBillingAPI)
		}
	}
	return nil
}

func accounts(ctx context.Context, c *apikit.Client) ([]string, error) {
	set := map[string]bool{}
	seen := map[string]bool{}
	token := ""
	for page := 0; page < 100; page++ {
		u := accountsURL
		if token != "" {
			u += "?pageToken=" + url.QueryEscape(token)
		}
		var body struct {
			Accounts []struct {
				AccountID string `json:"accountId"`
				ID        string `json:"id"`
				Name      string `json:"name"`
			} `json:"accounts"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.GetJSON(ctx, u, nil, &body); err != nil {
			return nil, err
		}
		for _, a := range body.Accounts {
			name := strings.TrimSpace(firstNonEmpty(a.AccountID, a.ID, a.Name))
			parts := strings.Split(strings.Trim(name, "/"), "/")
			if s := parts[len(parts)-1]; s != "" && validSlug(s) {
				set[s] = true
			}
		}
		token = strings.TrimSpace(body.NextPageToken)
		if token == "" || seen[token] {
			break
		}
		seen[token] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// summary returns the USD total of rated line items in [start, end).
func summary(ctx context.Context, c *apikit.Client, slug string, start, end time.Time) (float64, bool, error) {
	iso := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
	u := fmt.Sprintf("%s/%s/billing/summary?startTime=%s&endTime=%s", accountsURL, url.PathEscape(slug), url.QueryEscape(iso(start)), url.QueryEscape(iso(end)))
	var body struct {
		LineItems []struct {
			TotalCost *struct {
				Units        string `json:"units"`
				Nanos        *int64 `json:"nanos"`
				CurrencyCode string `json:"currencyCode"`
			} `json:"totalCost"`
		} `json:"lineItems"`
	}
	if err := c.GetJSON(ctx, u, nil, &body); err != nil {
		if apikit.IsStatus(err, 404) {
			return 0, false, fmt.Errorf("fireworks: billing summary not found for account %q", slug)
		}
		return 0, false, err
	}
	total, currency := 0.0, ""
	for _, it := range body.LineItems {
		tc := it.TotalCost
		if tc == nil || strings.TrimSpace(tc.Units) == "" || tc.Nanos == nil || strings.TrimSpace(tc.CurrencyCode) == "" {
			continue
		}
		units, ok := apikit.Num(tc.Units)
		if !ok {
			continue
		}
		code := strings.TrimSpace(tc.CurrencyCode)
		if currency == "" {
			currency = code
		}
		if code == currency {
			total += units + float64(*tc.Nanos)/1e9
		}
	}
	if currency == "" {
		return 0, true, nil // no rated spend in the window
	}
	usd, ok := apikit.ToUSD(total, currency)
	if !ok {
		return 0, false, fmt.Errorf("fireworks: unsupported currency %s", currency)
	}
	return usd, true, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
