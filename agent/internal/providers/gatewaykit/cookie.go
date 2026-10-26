package gatewaykit

import (
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// CookieKinds/Docs helpers for providers whose only credential is a browser
// session. Tally never reads browser cookie stores: the user pastes the Cookie
// header (CodexBar's "manual" cookie mode) with `tally keys set <id>`.

// RequireCookie returns the normalized pasted Cookie header or a setup error.
func RequireCookie(env *core.Env, id, site string) (string, error) {
	c := CookieHeader(Key(env))
	if c == "" {
		return "", fmt.Errorf("%s: no session cookie — sign in to %s, copy the request Cookie header from DevTools and run `tally keys set %s`", id, site, id)
	}
	return c, nil
}

// CookieDocs is the standard Docs line for manual-cookie providers.
func CookieDocs(id, site string) string {
	return "Manual session cookie: copy the Cookie header for " + site + " from browser DevTools and run `tally keys set " + id + "` (expires with the session)"
}
