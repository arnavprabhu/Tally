// Package typesafe ports CodexBar's TypeSafe plugin (browser-session only): it
// discovers the Next.js server-action id for getBillingOverviewResult from the
// billing page's JS chunks, then POSTs it to read spend + balance.
package typesafe

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const (
	defaultBase = "https://console.typesafe.ai"
	// Cloudflare blocks non-browser user agents.
	userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	maxChunks = 60
)

// Provider is the registered TypeSafe provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "typesafe", Name: "TypeSafe", Kinds: gatewaykit.APIKeyKinds, DefaultOn: true,
		Description: "TypeSafe billing-cycle spend and balance",
		Docs:        gatewaykit.CookieDocs("typesafe", "console.typesafe.ai"),
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

var (
	scriptSrcRe = regexp.MustCompile(`(?i)<script\b[^>]*\bsrc=["']([^"']+)["'][^>]*>`)
	actionRe    = regexp.MustCompile(`(?i)"([0-9a-f]{40,})"[^)]{0,150}"getBillingOverviewResult"`)
	loginRe     = regexp.MustCompile(`\\?"\(auth\)\\?",\{\\?"children\\?":\[\\?"login\\?"`)

	cacheMu     sync.Mutex
	cachedActID string // in-process cache (CodexBar caches 12h)
)

func expired() error {
	return fmt.Errorf("TypeSafe: session expired — paste a fresh Cookie header")
}

func check(resp *gatewaykit.Response) error {
	if resp.Status == 401 || resp.Status == 403 || (resp.Status >= 300 && resp.Status < 400) || loginRe.Match(resp.Body) {
		return expired()
	}
	if !resp.OK() {
		return &gatewaykit.StatusError{Name: "TypeSafe", Status: resp.Status}
	}
	return nil
}

func discover(ctx context.Context, c *gatewaykit.Client, base string) (string, error) {
	page, err := c.Get(ctx, base+"/settings/billing", map[string]string{"Accept": "text/html"})
	if err != nil {
		return "", err
	}
	if err := check(page); err != nil {
		return "", err
	}
	var urls []string
	for _, m := range scriptSrcRe.FindAllStringSubmatch(string(page.Body), -1) {
		src := m[1]
		if strings.HasPrefix(src, "/") {
			src = base + src
		}
		if !strings.HasPrefix(src, base+"/") || !strings.Contains(strings.ToLower(src), ".js") {
			continue
		}
		urls = append(urls, src)
		if len(urls) >= maxChunks {
			break
		}
	}
	for _, u := range urls {
		chunk, err := c.Get(ctx, u, map[string]string{"Cookie": "", "Accept": "*/*"})
		if err != nil || !chunk.OK() {
			continue
		}
		if m := actionRe.FindSubmatch(chunk.Body); m != nil {
			return string(m[1]), nil
		}
	}
	return "", fmt.Errorf("TypeSafe: billing page format changed (action id not found)")
}

func post(ctx context.Context, c *gatewaykit.Client, base, id string) (*gatewaykit.Response, error) {
	return c.Do(ctx, "POST", base+"/settings/billing", []any{}, map[string]string{
		"Origin": defaultBase, "Next-Action": id, "Accept": "text/x-component", "Content-Type": "application/json",
	})
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	cookie, err := gatewaykit.RequireCookie(env, "typesafe", "console.typesafe.ai")
	if err != nil {
		return err
	}
	r.SetAccount("typesafe:browser-session", "TypeSafe (browser session)", "", core.BillingAPI)
	base, err := gatewaykit.BaseURL(env, defaultBase)
	if err != nil {
		return err
	}
	c := gatewaykit.NewClient(env, "TypeSafe", map[string]string{"Cookie": cookie, "User-Agent": userAgent})
	cacheMu.Lock()
	id := cachedActID
	cacheMu.Unlock()
	if id == "" {
		if id, err = discover(ctx, c, base); err != nil {
			return err
		}
	}
	resp, err := post(ctx, c, base, id)
	if err != nil {
		return err
	}
	if resp.Status == 404 && resp.Header.Get("x-nextjs-action-not-found") == "1" {
		if id, err = discover(ctx, c, base); err != nil {
			return err
		}
		if resp, err = post(ctx, c, base, id); err != nil {
			return err
		}
	}
	if err := check(resp); err != nil {
		return err
	}
	cacheMu.Lock()
	cachedActID = id
	cacheMu.Unlock()
	// RSC flight response: lines "N:<json>"; find the object with an "ok" key.
	var result struct {
		OK   *bool `json:"ok"`
		Data struct {
			Billing *struct {
				Spent      *gatewaykit.Num `json:"spent"`
				Balance    *gatewaykit.Num `json:"balance"`
				CycleLabel string          `json:"cycleLabel"`
				Plan       string          `json:"plan"`
			} `json:"billing"`
		} `json:"data"`
	}
	found := false
	for _, line := range strings.Split(string(resp.Body), "\n") {
		i := strings.Index(line, ":")
		if i < 1 {
			continue
		}
		if json.Unmarshal([]byte(strings.TrimSpace(line[i+1:])), &result) == nil && result.OK != nil {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("TypeSafe: billing response format changed (missing result)")
	}
	if !*result.OK {
		return fmt.Errorf("TypeSafe: billing request failed")
	}
	b := result.Data.Billing
	if b == nil || b.Spent == nil || b.Balance == nil {
		return fmt.Errorf("TypeSafe: billing response format changed (missing billing numbers)")
	}
	plan := gatewaykit.TitleCase(b.Plan)
	if b.Plan == "free_plan" {
		plan = "Free"
	}
	r.Account.PlanName = plan
	r.Balance("credits", "Balance", b.Balance.F(), "usd")
	label := "Spent this cycle"
	if b.CycleLabel != "" {
		label = "Spent (" + b.CycleLabel + ")"
	}
	r.AddLimit(core.Limit{Window: "cycle_spend", Label: label, Used: core.F64(b.Spent.F()), Unit: "usd"})
	return nil
}
