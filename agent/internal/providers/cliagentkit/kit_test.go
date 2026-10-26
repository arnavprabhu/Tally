package cliagentkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestScanOpenCodeDB(t *testing.T) {
	p := kittest.OpenCodeFixture(t, t.TempDir())
	rows, err := ScanOpenCodeDB(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4: %+v", len(rows), rows)
	}
	byKey := map[string]OpenCodeRow{}
	for _, r := range rows {
		byKey[r.ID+":"+r.PartID] = r
	}
	p1 := byKey["m1:p1"]
	if p1.Tokens.Input != 100 || p1.Tokens.CacheRead != 1000 || p1.Cost != 0.5 || p1.Model != "claude-sonnet-4-5" || p1.Dir != "/Users/x/projA" {
		t.Errorf("p1 = %+v", p1)
	}
	if p2 := byKey["m1:p2"]; p2.Tokens.Reasoning != 5 || p2.Tokens.CacheWrite != 7 || p2.Time.Sub(p1.Time) != time.Second {
		t.Errorf("p2 = %+v", p2)
	}
	if m2 := byKey["m2:"]; m2.ProviderID != "opencode-go" || m2.Cost != 0.01 || m2.Tokens.Output != 6 {
		t.Errorf("m2 = %+v", m2)
	}
	if v1 := byKey["v1:"]; v1.Dir != "/Users/x/projB" || v1.Model != "z-ai/glm-5.3-flash" || v1.Tokens.Input != 40 {
		t.Errorf("v1 = %+v", v1)
	}
	evs := OpenCodeEvents("opencode", rows, func(r OpenCodeRow) bool { return r.ProviderID != "opencode-go" })
	if len(evs) != 3 {
		t.Fatalf("events = %d", len(evs))
	}
	for _, e := range evs {
		if e.Project != "projA" && e.Project != "projB" {
			t.Errorf("project leak: %q", e.Project)
		}
		if e.DedupeKey == "" || e.Requests != 1 {
			t.Errorf("event %+v", e)
		}
	}
	if !OpenCodeHasGo(p) {
		t.Error("OpenCodeHasGo = false")
	}
}

func TestReadOpenCodeCredentials(t *testing.T) {
	p := kittest.OpenCodeFixture(t, t.TempDir())
	creds, ok := ReadOpenCodeCredentials(context.Background(), p, "opencode-go", "opencode")
	if !ok || len(creds) != 2 {
		t.Fatalf("creds = %v %v", creds, ok)
	}
	if creds[0].Token(kittest.Now) != "go-key-123" {
		t.Error("go key")
	}
	if creds[1].Token(kittest.Now) != "" {
		t.Error("expired oauth must not be used")
	}
}

func TestStripJSONC(t *testing.T) {
	in := "// header\n{\n \"a\": \"x//y\", /* c */ \"b\": [1,2,],\n}\n"
	var v map[string]any
	if err := json.Unmarshal(StripJSONC([]byte(in)), &v); err != nil {
		t.Fatal(err)
	}
	if v["a"] != "x//y" || len(v["b"].([]any)) != 2 {
		t.Errorf("got %v", v)
	}
}

func TestParseCookieInput(t *testing.T) {
	c := ParseCookieInput(`curl 'https://qoder.com.cn/api/v2/me/usages/big_model_credits' -H 'accept: */*' -H 'cookie: a=1; b=2' --compressed`)
	if c.Cookie != "a=1; b=2" || c.Host != "qoder.com.cn" {
		t.Errorf("curl: %+v", c)
	}
	if c := ParseCookieInput("Cookie: x=y"); c.Cookie != "x=y" {
		t.Errorf("header: %+v", c)
	}
	if c := ParseCookieInput("x=y; z=w"); c.Cookie != "x=y; z=w" {
		t.Errorf("bare: %+v", c)
	}
	if c := ParseCookieInput("  fk-abc123  "); c.Token != "fk-abc123" || c.Cookie != "" {
		t.Errorf("token: %+v", c)
	}
	raw := "GET /api HTTP/1.1\nHost: qoder.com\nCookie: s=1\n"
	if c := ParseCookieInput(raw); c.Cookie != "s=1" || c.Host != "qoder.com" {
		t.Errorf("raw: %+v", c)
	}
}

func TestParseTimeAndWindows(t *testing.T) {
	for _, v := range []any{"2026-10-26T15:00:00Z", float64(1793026800000), float64(1793026800), "2026-10-26 15:00:00"} {
		ts, ok := ParseTime(v)
		if !ok || !ts.Equal(time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)) {
			t.Errorf("ParseTime(%v) = %v %v", v, ts, ok)
		}
	}
	now := kittest.Now
	p, r, ok := OpenCodeWindow(map[string]any{"usagePercent": 0.5, "resetInSec": 60.0}, now, false)
	if !ok || p != 0.5 || r == nil || !r.Equal(now.Add(time.Minute)) {
		t.Errorf("api window %v %v", p, r)
	}
	p, _, _ = OpenCodeWindow(map[string]any{"usedMicroCents": 25.0, "limitMicroCents": 100.0}, now, true)
	if p != 25 {
		t.Errorf("meter pct %v", p)
	}
	if out, reas := SplitReasoning(10, 4); out != 6 || reas != 4 {
		t.Error("SplitReasoning")
	}
}

func TestFetchJSONErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ok" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"nope"}`))
			return
		}
		_, _ = w.Write([]byte(`{"a":1}`))
	}))
	defer srv.Close()
	var out map[string]any
	err := FetchJSON(context.Background(), srv.Client(), "GET", srv.URL, map[string]string{"Authorization": "Bearer bad"}, nil, &out)
	if !IsAuthError(err) {
		t.Fatalf("want auth error, got %v", err)
	}
	if err := FetchJSON(context.Background(), srv.Client(), "GET", srv.URL, map[string]string{"Authorization": "Bearer ok"}, nil, &out); err != nil || out["a"] != 1.0 {
		t.Fatalf("ok: %v %v", err, out)
	}
}
