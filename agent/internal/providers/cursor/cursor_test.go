package cursor

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
	_ "modernc.org/sqlite"
)

const summaryFixture = `{
 "billingCycleStart":"2026-10-01T00:00:00.000Z","billingCycleEnd":"2026-11-01T00:00:00.000Z",
 "membershipType":"pro","limitType":"user",
 "individualUsage":{"plan":{"enabled":true,"used":1200,"limit":2000,"autoPercentUsed":30,"apiPercentUsed":70,"totalPercentUsed":60},
   "onDemand":{"enabled":true,"used":250,"limit":5000}}
}`

const eventsFixture = `{"totalUsageEventsCount":3,"usageEventsDisplay":[
 {"timestamp":"1793028600000","model":"claude-4.5-sonnet","tokenUsage":{"inputTokens":100,"outputTokens":50,"cacheReadTokens":1000,"cacheWriteTokens":10,"totalCents":1.5}},
 {"timestamp":"1793029000000","model":"claude-4.5-sonnet","tokenUsage":{"inputTokens":10,"outputTokens":5,"totalCents":0.5}},
 {"timestamp":"1793020000000","model":"gpt-5","tokenUsage":{"inputTokens":7,"outputTokens":3}}
]}`

func writeStateDB(t *testing.T, home, token string) {
	t.Helper()
	p := filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb")
	os.MkdirAll(filepath.Dir(p), 0o755)
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`)
	db.Exec(`INSERT INTO ItemTable VALUES ('cursorAuth/accessToken', ?), ('cursorAuth/cachedEmail', 'dev@example.com'), ('cursorAuth/stripeMembershipType', 'pro')`, token)
}

func TestCollectFromAppSession(t *testing.T) {
	home := t.TempDir()
	tok := idekit.FakeJWT(map[string]any{"sub": "auth0|user_ABC", "exp": 4102444800})
	writeStateDB(t, home, tok)

	var sawCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawCookie = r.Header.Get("Cookie")
		switch r.URL.Path {
		case "/api/usage-summary":
			io.WriteString(w, summaryFixture)
		case "/api/auth/me":
			io.WriteString(w, `{"email":"dev@example.com","sub":"auth0|user_ABC"}`)
		case "/api/usage":
			io.WriteString(w, `{"gpt-4":{"numRequests":0,"maxRequestUsage":null}}`)
		case "/api/dashboard/get-filtered-usage-events":
			if r.Header.Get("Origin") == "" {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, eventsFixture)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL

	env := idekit.TestEnv(home, srv.Client(), "")
	if !detect(env) {
		t.Fatal("detect")
	}
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sawCookie, "WorkosCursorSessionToken=user_ABC%3A%3A") {
		t.Fatalf("cookie %q", sawCookie)
	}
	a := res.Accounts[0]
	if a.PlanName != "Cursor Pro" || *a.PlanMonthlyUSD != 20 || a.Label != "dev@example.com" || a.BillingMode != core.BillingSubscription {
		t.Fatalf("%+v", a)
	}
	byWin := map[string]core.Limit{}
	for _, l := range res.Limits {
		byWin[l.Window] = l
	}
	if l := byWin["monthly"]; *l.UsedPercent != 60 || *l.Used != 12 || *l.Limit != 20 || l.ResetsAt == nil {
		t.Fatalf("monthly %+v", l)
	}
	if *byWin["monthly_auto"].UsedPercent != 30 || *byWin["monthly_api"].UsedPercent != 70 {
		t.Fatal("auto/api")
	}
	if l := byWin["on_demand"]; *l.Used != 2.5 || *l.Limit != 50 {
		t.Fatalf("on demand %+v", l)
	}
	if !res.Replace || len(res.Events) != 2 {
		t.Fatalf("events %+v", res.Events)
	}
	var sonnet core.UsageEvent
	for _, e := range res.Events {
		if e.Model == "claude-4.5-sonnet" {
			sonnet = e
		}
	}
	if sonnet.Requests != 2 || sonnet.Tokens.Input != 110 || sonnet.Tokens.CacheRead != 1000 || sonnet.CostUSD != 0.02 || sonnet.Source != core.SourceProviderAPI {
		t.Fatalf("%+v", sonnet)
	}
}

func TestExpiredTokenAndManualCookie(t *testing.T) {
	home := t.TempDir()
	writeStateDB(t, home, idekit.FakeJWT(map[string]any{"sub": "auth0|u1", "exp": 1000}))
	env := idekit.TestEnv(home, nil, "")
	if s, _ := resolveSessions(context.Background(), env); len(s) != 0 {
		t.Fatal("expired token must not be used")
	}
	env = idekit.TestEnv(home, nil, "Cookie: WorkosCursorSessionToken=abc")
	s, err := resolveSessions(context.Background(), env)
	if err != nil || len(s) != 1 || s[0].cookie != "WorkosCursorSessionToken=abc" {
		t.Fatalf("%+v %v", s, err)
	}
}

// A Cursor API key (what T3 Code and cursor-agent take as CURSOR_API_KEY) is exchanged
// for an access token, which then works like the app's session.
func TestManualAPIKeyIsExchanged(t *testing.T) {
	tok := idekit.FakeJWT(map[string]any{"sub": "auth0|user_42", "email": "me@x.com", "exp": 4102444800})
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/auth/exchange_user_api_key" {
			w.WriteHeader(404)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		if gotAuth != "Bearer key_abc123" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"accessToken":"`+tok+`"}`)
	}))
	defer srv.Close()
	orig := apiBase
	defer func() { apiBase = orig }()
	apiBase = srv.URL

	env := idekit.TestEnv(t.TempDir(), srv.Client(), "key_abc123")
	s, err := resolveSessions(context.Background(), env)
	if err != nil || len(s) != 1 || s[0].cookie != "WorkosCursorSessionToken=user_42%3A%3A"+tok || s[0].email != "me@x.com" {
		t.Fatalf("%+v %v (auth %q)", s, err, gotAuth)
	}

	env = idekit.TestEnv(t.TempDir(), srv.Client(), "key_wrong")
	if s, err := resolveSessions(context.Background(), env); err == nil || len(s) != 0 {
		t.Fatalf("a rejected API key must be an error, got %+v", s)
	}
}

func TestLegacyRequestsAndOverlap(t *testing.T) {
	b := idekit.NewBuilder(id)
	max, used := 500.0, 120.0
	var l LegacyUsage
	l.GPT4 = &struct {
		NumRequests      *float64 `json:"numRequests"`
		NumRequestsTotal *float64 `json:"numRequestsTotal"`
		MaxRequestUsage  *float64 `json:"maxRequestUsage"`
	}{NumRequestsTotal: &used, MaxRequestUsage: &max}
	summaryLimits(b, &UsageSummary{}, &l, nil, idekit.TestEnv("", nil, "").Now)
	if lim := b.R.Limits[0]; lim.Unit != "requests" || *lim.UsedPercent != 24 {
		t.Fatalf("%+v", lim)
	}
	a := usageEvent{raw: "a"}
	c := usageEvent{raw: "c"}
	got := dropBoundaryOverlap([][]usageEvent{{a, c}, {c, a}}, 1)
	if len(got) != 3 {
		t.Fatalf("%d", len(got))
	}
}
