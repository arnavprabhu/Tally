// Package museai reports muse.ai (Meta's personal agent) weekly token allowance usage
// by posting the settings dialog's Next.js server action (fetchSubscriptionAction) with
// a muse.ai session Cookie header (`tally keys set museai`). The action id changes per
// deploy; it is discovered from the page's JS chunks and cached in memory (or pinned with
// option action_id). Port of CodexBar Resources/Plugins/museai.js.
package museai

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "museai"

var origin = "https://muse.ai"

var (
	actionMu     sync.Mutex
	cachedAction string
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Muse (muse.ai)",
			Kinds:       []core.Kind{core.KindAPIKey},
			Description: "muse.ai weekly token allowance %",
			Docs:        "Sign in at muse.ai, DevTools → copy the Cookie header: `tally keys set museai`",
		},
		CollectFn: collect,
	})
}

func signedOut(r *idekit.Response) bool {
	return r.Status == 401 || r.Status == 403 || strings.HasPrefix(r.Header.Get("Location"), "https://auth.muse.ai/")
}

func stale(r *idekit.Response) bool {
	return r.Status == 404 && strings.Contains(strings.ToLower(string(r.Body)), "server action not found")
}

func postAction(ctx context.Context, env *core.Env, cookie, action string) (*idekit.Response, error) {
	return idekit.Do(ctx, env, idekit.Request{Method: "POST", URL: origin + "/", NoRedirect: true,
		Header: map[string]string{
			"Cookie": cookie, "Accept": "text/x-component", "Next-Action": action, "Origin": origin,
			"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
			"User-Agent": idekit.BrowserUA, "Content-Type": "text/plain;charset=UTF-8",
		},
		Body: `[{"includeAgreement":true}]`,
	})
}

var (
	chunkRE    = regexp.MustCompile(`static/chunks/[\w~.-]+\.js`)
	moduleRE   = regexp.MustCompile(`\.A\((\d+)\)\.then\(\(\{[^}]*Settings`)
	actionIDRE = regexp.MustCompile(`"([0-9a-f]{40,})",[^"]{0,200}"fetchSubscriptionAction"`)
)

func chunkPaths(text string, limit int) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range chunkRE.FindAllString(text, -1) {
		p := "/_next/" + m
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func fetchText(ctx context.Context, env *core.Env, path string) string {
	r, err := idekit.Do(ctx, env, idekit.Request{URL: origin + path, Header: map[string]string{"Accept": "*/*", "User-Agent": idekit.BrowserUA}})
	if err != nil || r.Status != 200 {
		return ""
	}
	return string(r.Body)
}

// discover finds the current fetchSubscriptionAction id ("" + nil when signed out).
func discover(ctx context.Context, env *core.Env, cookie string) (string, error) {
	page, err := idekit.Do(ctx, env, idekit.Request{URL: origin + "/", NoRedirect: true,
		Header: map[string]string{"Cookie": cookie, "Accept": "text/html", "User-Agent": idekit.BrowserUA}})
	if err != nil {
		return "", err
	}
	if signedOut(page) || (page.Status >= 300 && page.Status < 400) {
		return "", nil
	}
	if page.Status != 200 {
		return "", idekit.Errf(id, "muse.ai returned HTTP %d", page.Status)
	}
	var text strings.Builder
	for _, p := range chunkPaths(string(page.Body), 96) {
		text.WriteString("\n")
		text.WriteString(fetchText(ctx, env, p)) // static chunks never get cookies
		mod := moduleRE.FindStringSubmatch(text.String())
		if mod == nil {
			continue
		}
		loader := regexp.MustCompile(`[,{\[]` + mod[1] + `,\w+=>\{\w+\.v\(\w+=>Promise\.all\(\[([^\]]*)`).FindStringSubmatch(text.String())
		if loader == nil {
			continue
		}
		for _, sp := range chunkPaths(loader[1], 32) {
			if m := actionIDRE.FindStringSubmatch(fetchText(ctx, env, sp)); m != nil {
				return m[1], nil
			}
		}
		break
	}
	return "", idekit.Errf(id, "could not find the subscription server action (muse.ai may have changed)")
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	cookie := idekit.CookieHeader(idekit.Key(env), "")
	if cookie == "" {
		return nil, idekit.Errf(id, "%v", idekit.ErrNoCredential)
	}
	actionMu.Lock()
	action := cachedAction
	actionMu.Unlock()
	if o := idekit.Opt(env, "action_id"); o != "" {
		action = o
	}
	var resp *idekit.Response
	var err error
	if action != "" {
		if resp, err = postAction(ctx, env, cookie, action); err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
	}
	if resp == nil || stale(resp) {
		if action, err = discover(ctx, env, cookie); err != nil {
			return nil, err
		}
		if action == "" {
			return nil, idekit.Errf(id, "session expired; paste a fresh muse.ai Cookie header")
		}
		if resp, err = postAction(ctx, env, cookie, action); err != nil {
			return nil, idekit.Errf(id, "%v", err)
		}
	}
	if signedOut(resp) {
		return nil, idekit.Errf(id, "session expired; paste a fresh muse.ai Cookie header")
	}
	if resp.Status != 200 {
		return nil, idekit.Errf(id, "muse.ai returned HTTP %d", resp.Status)
	}
	res, err := parse(string(resp.Body))
	if err == nil {
		actionMu.Lock()
		cachedAction = action
		actionMu.Unlock()
	}
	return res, err
}

var flightRE = regexp.MustCompile(`^[0-9a-f]+:(\{.*\})\s*$`)

func parse(body string) (*core.Result, error) {
	var sub map[string]any
	for _, line := range strings.Split(body, "\n") {
		m := flightRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var row map[string]any
		if json.Unmarshal([]byte(m[1]), &row) == nil && idekit.Bool(row["success"]) {
			sub = idekit.Obj(row["subscription"])
		}
	}
	pct, ok := idekit.Num(idekit.Get(sub, "usage", "percentUsed"))
	if !ok {
		return nil, idekit.Errf(id, "unexpected muse.ai response")
	}
	plan := idekit.Str(idekit.Get(sub, "tier", "name"))
	if plan == "" {
		plan = idekit.Str(sub["usageRowLabel"])
	}
	billing := core.BillingSubscription
	if strings.EqualFold(plan, "free") {
		billing = core.BillingFree
	}
	b := idekit.NewBuilder(id).Account("", "", plan, billing, nil)
	b.Pct("weekly", "Weekly tokens", pct, idekit.TimeP(idekit.Get(sub, "usage", "resetsAt")))
	if bal, ok := idekit.Num(sub["topupBalance"]); ok {
		if tot, ok := idekit.Num(sub["topupTotal"]); ok && tot > 0 {
			b.Amount("topup", "Additional tokens ($)", "usd", (tot-bal)/1e6, tot/1e6, nil)
		}
	}
	return b.Result(), nil
}
