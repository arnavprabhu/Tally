package safehttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCrossHostRedirectDoesNotLeakCustomHeader(t *testing.T) {
	var leaked []string
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = append(leaked, r.Header.Get("X-Api-Key"))
		w.WriteHeader(http.StatusOK)
	}))
	defer evil.Close()
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	}))
	defer vendor.Close()

	// Sanity: a plain client really would forward the custom header.
	req, _ := http.NewRequest(http.MethodGet, vendor.URL, nil)
	req.Header.Set("X-Api-Key", "secret")
	if resp, err := (&http.Client{}).Do(req); err == nil {
		resp.Body.Close()
	}
	if len(leaked) != 1 || leaked[0] != "secret" {
		t.Fatalf("precondition: expected stdlib to forward the header, got %q", leaked)
	}
	leaked = nil

	req, _ = http.NewRequest(http.MethodGet, vendor.URL, nil)
	req.Header.Set("X-Api-Key", "secret")
	resp, err := Client(&http.Client{}).Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || !errors.Is(err, ErrRedirect) {
		t.Fatalf("want refused redirect, got %v", err)
	}
	if len(leaked) != 0 {
		t.Fatalf("redirect target received the request (header %q)", leaked)
	}
}

func TestSameHostRedirectFollowed(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		got = r.Header.Get("X-Api-Key")
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/old", nil)
	req.Header.Set("X-Api-Key", "k")
	resp, err := Client(nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got != "k" || resp.Request.URL.Path != "/new" {
		t.Fatalf("same-host redirect not followed: %q %s", got, resp.Request.URL)
	}
}

func TestCheckRedirectPolicy(t *testing.T) {
	mk := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"https://api.example.com/a", "https://api.example.com/b", true},
		{"https://example.com/a", "https://www.example.com/b", true},
		{"http://example.com/a", "https://example.com/b", true},
		{"https://example.com:443/a", "https://example.com/b", true},
		{"https://example.com/a", "http://example.com/b", false},
		{"https://api.example.com/a", "https://example.com/b", false},
		{"https://example.com/a", "https://example.com.evil.test/b", false},
		{"https://example.com/a", "https://evilexample.com/b", false},
		{"http://127.0.0.1:1234/a", "http://127.0.0.1:9999/b", false},
	}
	for _, c := range cases {
		err := CheckRedirect(mk(c.to), []*http.Request{mk(c.from)})
		if (err == nil) != c.ok {
			t.Errorf("%s -> %s: err=%v, want ok=%v", c.from, c.to, err, c.ok)
		}
	}
}

func TestCheckVendorURL(t *testing.T) {
	cases := []struct {
		raw string
		ok  bool
	}{
		{"https://chatgpt.com/backend-api", true},
		{"https://chat.openai.com/backend-api", true},
		{"http://127.0.0.1:8080/backend-api", true},
		{"http://localhost:8080", true},
		{"http://[::1]:9/x", true},
		{"http://localhost.attacker.example/backend-api", false},
		{"http://127.0.0.1.attacker.example/x", false},
		{"http://chatgpt.com/backend-api", false},
		{"https://chatgpt.com.attacker.example/x", false},
		{"https://evilchatgpt.com/x", false},
		{"https://user:pw@chatgpt.com/x", false},
		{"ftp://chatgpt.com/x", false},
		{"not a url", false},
	}
	for _, c := range cases {
		if err := CheckVendorURL(c.raw, "chatgpt.com", "openai.com"); (err == nil) != c.ok {
			t.Errorf("%s: err=%v want ok=%v", c.raw, err, c.ok)
		}
	}
}

func TestCheckOverride(t *testing.T) {
	if d := VendorDomain("https://ai-gateway.vercel.sh/v1"); d != "vercel.sh" {
		t.Fatalf("VendorDomain = %q", d)
	}
	ok := []string{
		"https://ai-gateway.vercel.sh", "https://eu.vercel.sh/x", "https://VERCEL.SH.",
		"http://127.0.0.1:8080", "http://localhost", "https://[::1]:9",
	}
	for _, u := range ok {
		if err := CheckOverride(u, "https://ai-gateway.vercel.sh"); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	bad := []string{
		"https://evil.example", "http://ai-gateway.vercel.sh", "https://vercel.sh.evil.example",
		"https://evilvercel.sh", "https://user:pw@vercel.sh", "https://localhost.evil.example",
		"ftp://vercel.sh", "vercel.sh", "", "https://127.0.0.1.nip.io",
	}
	for _, u := range bad {
		if err := CheckOverride(u, "https://ai-gateway.vercel.sh"); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
	if err := CheckOverride("https://api.z.ai", "https://open.bigmodel.cn", "z.ai"); err != nil {
		t.Errorf("extra domain refused: %v", err)
	}
}
