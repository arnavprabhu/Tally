package museai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const actionID = "0123456789abcdef0123456789abcdef01234567"

func TestMuseAIDiscoveryAndParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST":
			if r.Header.Get("Next-Action") != actionID {
				w.WriteHeader(404)
				io.WriteString(w, "Server action not found.")
				return
			}
			io.WriteString(w, "0:{\"a\":1}\n1:{\"success\":true,\"subscription\":{\"usage\":{\"percentUsed\":37,\"resetsAt\":1793500000},\"tier\":{\"name\":\"Power\"},\"topupBalance\":2000000,\"topupTotal\":5000000}}\n")
		case r.URL.Path == "/":
			io.WriteString(w, `<script src="/_next/static/chunks/app-1.js"></script>`)
		case r.URL.Path == "/_next/static/chunks/app-1.js":
			io.WriteString(w, `x.A(4242).then(({preloadHatchSettingsData:a})=>a()); var m={4242,e=>{e.v(t=>Promise.all(["static/chunks/settings-9.js"]`)
		case r.URL.Path == "/_next/static/chunks/settings-9.js":
			io.WriteString(w, `createServerReference("`+actionID+`",callServer,void 0,findSourceMapURL,"fetchSubscriptionAction")`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	origin = srv.URL
	cachedAction = "stale0000000000000000000000000000000000000"
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "__Secure-session=x"))
	if err != nil {
		t.Fatal(err)
	}
	if cachedAction != actionID || res.Accounts[0].PlanName != "Power" || *res.Limits[0].UsedPercent != 37 || *res.Limits[1].Used != 3 {
		t.Fatalf("%v %+v %+v", cachedAction, res.Accounts, res.Limits)
	}
	if _, err := parse("garbage"); err == nil || !strings.Contains(err.Error(), "unexpected") {
		t.Fatal(err)
	}
}
