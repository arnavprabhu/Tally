package idekit

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestCookieHeader(t *testing.T) {
	cases := map[string]string{
		"abc":              "sess=abc",
		"Cookie: a=1; b=2": "a=1; b=2",
		"a=1":              "a=1",
		`curl 'https://x.dev/api' -H 'accept: */*' -H 'Cookie: s=1; t=2' --compressed`: "s=1; t=2",
		`curl "https://x.dev" -b "s=9"`: "s=9",
	}
	for in, want := range cases {
		if got := CookieHeader(in, "sess"); got != want {
			t.Errorf("CookieHeader(%q)=%q want %q", in, got, want)
		}
	}
	if v := CookieValue("a=1; session_id=xyz; b=2", "session_id"); v != "xyz" {
		t.Fatal(v)
	}
	if f := FilterCookies("a=1; keep=2; x=3", "keep"); f != "keep=2" {
		t.Fatal(f)
	}
}

func TestBearerToken(t *testing.T) {
	for in, want := range map[string]string{
		"Bearer abc":                "abc",
		"Authorization: Bearer abc": "abc",
		"abc":                       "abc",
		`curl 'https://x' -H 'authorization: Bearer zz'`: "zz",
	} {
		if got := BearerToken(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestJWTAndTime(t *testing.T) {
	// {"sub":"auth0|user_1","exp":2000000000}
	tok := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhdXRoMHx1c2VyXzEiLCJleHAiOjIwMDAwMDAwMDB9.sig"
	c, err := JWTClaims(tok)
	if err != nil || c["sub"] != "auth0|user_1" {
		t.Fatalf("%v %v", c, err)
	}
	if JWTExpiry(tok).Unix() != 2000000000 || !IsJWT(tok) {
		t.Fatal("exp")
	}
	if ParseTime("2026-10-26T15:00:00Z").Unix() != 1793026800 {
		t.Fatal("iso")
	}
	if ParseTime(float64(1793026800000)).Unix() != 1793026800 || ParseTime("1793026800").Unix() != 1793026800 {
		t.Fatal("unix")
	}
	if f, ok := Num("1,234.5"); !ok || f != 1234.5 {
		t.Fatal("num")
	}
}

func TestProtoRoundTrip(t *testing.T) {
	inner := ProtoAppendBytes(nil, 2, []byte("Pro"))
	msg := ProtoAppendBytes(nil, 1, inner)
	msg = ProtoAppendVarint(msg, 14, 73)
	fs, err := ProtoDecode(msg)
	if err != nil || len(fs) != 2 || fs[1].Num != 14 || fs[1].Varint != 73 {
		t.Fatalf("%v %v", fs, err)
	}
}

func TestReadItemTable(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.vscdb")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		t.Fatal(err)
	}
	utf16 := []byte{'h', 0, 'i', 0}
	if _, err := db.Exec(`INSERT INTO ItemTable VALUES ('a', 'text'), ('b', ?)`, utf16); err != nil {
		t.Fatal(err)
	}
	db.Close()
	m, err := ReadItemTable(p, "a", "b", "missing")
	if err != nil || m["a"] != "text" || m["b"] != "hi" || len(m) != 2 {
		t.Fatalf("%v %v", m, err)
	}
	// no sidecar files created next to the DB
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("unexpected files: %d", len(entries))
	}
}

func TestJSONAndHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/401" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"x":1}`))
	}))
	defer srv.Close()
	env := &core.Env{HTTP: srv.Client()}
	var m map[string]any
	if err := JSON(context.Background(), env, Request{URL: srv.URL + "/ok"}, &m); err != nil || m["x"] != float64(1) {
		t.Fatal(err)
	}
	err := JSON(context.Background(), env, Request{URL: srv.URL + "/401?secret=1"}, &m)
	if !IsUnauthorized(err) {
		t.Fatal(err)
	}
	if got := err.Error(); got != "HTTP 401 from "+srv.URL+"/401" {
		t.Fatal(got)
	}
}

func TestBuilder(t *testing.T) {
	b := NewBuilder("x").Account("id", "me@x.com", "Pro", core.BillingSubscription, Price(20))
	reset := time.Unix(1, 0)
	b.Pct("monthly", "Monthly", 150, &reset).Amount("credits", "Credits", "credits", 5, 10, nil)
	r := b.Result()
	if len(r.Accounts) != 1 || *r.Limits[0].UsedPercent != 100 || *r.Limits[1].UsedPercent != 50 {
		t.Fatalf("%+v", r)
	}
	if r.Limits[0].AccountKey != core.AccountKey("id") {
		t.Fatal("account key")
	}
}

func TestDoErrorOmitsQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	u := srv.URL
	srv.Close() // connection refused
	_, err := Do(context.Background(), &core.Env{}, Request{URL: u + "/api?user=secret-id"})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "secret-id") {
		t.Fatalf("error leaks query: %v", err)
	}
}

func TestReadItemTableCacheInvalidates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.vscdb")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB); INSERT INTO ItemTable VALUES ('k', 'one')`); err != nil {
		t.Fatal(err)
	}
	if m, err := ReadItemTable(p, "k"); err != nil || m["k"] != "one" {
		t.Fatalf("%v %v", m, err)
	}
	// Cached: returned copies must not alias the cache.
	m, _ := ReadItemTable(p, "k")
	m["k"] = "mutated"
	if m2, _ := ReadItemTable(p, "k"); m2["k"] != "one" {
		t.Fatalf("cache aliased: %v", m2)
	}
	if _, err := db.Exec(`INSERT INTO ItemTable VALUES ('k', 'a much longer second value')`); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(p, future, future)
	if m, err := ReadItemTable(p, "k"); err != nil || m["k"] != "a much longer second value" {
		t.Fatalf("stale cache: %v %v", m, err)
	}
}
