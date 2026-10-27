package all_test

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/all"
)

const (
	evilHost = "evil.example"
	secret   = "tly-secret-credential-123456"
)

// fakeJWT carries the claims providers read before calling out (groq org, expiry).
func fakeJWT() string {
	enc := base64.RawURLEncoding.EncodeToString
	payload := `{"exp":4102444800,"https://groq.com/organization":{"id":"org_1"},"sub":"u"}`
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(payload)) + "." + enc([]byte("sig"))
}

// TestCredentialBaseURLOverridesStayOnVendorHosts: a configured/env base-URL override
// receives the provider's key/cookie/token, so for vendor (SaaS) providers it must stay
// on the vendor's domain (https; exact loopback for tests/proxies). An attacker host
// must be refused before any request is made. Every connection the client opens is
// routed to one TLS test server, which records the Host each request was meant for.
//
// Self-hosted providers (litellm, llmproxy, bifrost, sub2api, aixy, llmman, wayfinder)
// and copilot's GitHub Enterprise host are deliberately excluded: there the configured
// URL *is* the user's own server, so no vendor allowlist exists.
func TestCredentialBaseURLOverridesStayOnVendorHosts(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{} // provider id → requests that reached evil.example
	var current string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(strings.Split(r.Host, ":")[0], evilHost) {
			mu.Lock()
			hits[current]++
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	hc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}

	evil := "https://" + evilHost
	jwt := fakeJWT()
	common := map[string]string{
		"base_url": evil, "api_url": evil, "stytch_url": evil, "quota_url": evil,
		"api_base_url": evil, "team_id": "team_1", "project_id": "p1", "workspace_id": "w1",
		"workspace": "w1", "project": "p1", "api_key_id": "k1", "org": "o1", "organization": "o1",
		"session_jwt": jwt,
	}
	keys := map[string]string{
		"mimo":   "api-platform_serviceToken=" + secret + "; userId=1",
		"groq":   jwt,
		"vercel": secret,
	}
	ids := []string{
		// gatewaykit vendor providers
		"poe", "parallel", "clawrouter", "vercel", "sofya", "sailresearch", "exa", "soniox", "fal",
		"cosmic", "lithosai", "flora", "munito", "deepgram", "abliteration", "typesafe", "linkup",
		"elevenlabs", "xapi", "aiand", "langdock", "futureagi", "atlascloud", "replicate",
		"huggingface", "tavily", "tinyapi", "aerostack", "chatbox", "abacus", "zenmux", "neuralwatt",
		// apikit / idekit providers with a URL override
		"openrouter", "chutes", "groq", "alibaba", "mimo", "kimi", "codebuff",
	}
	byID := map[string]core.Provider{}
	for _, p := range core.All() {
		byID[p.Info().ID] = p
	}
	for _, id := range ids {
		p := byID[id]
		if p == nil {
			t.Errorf("%s: provider not registered", id)
			continue
		}
		opts := map[string]string{}
		for k, v := range common {
			opts[k] = v
		}
		key := secret
		if k, ok := keys[id]; ok {
			key = k
		}
		env := (&core.Env{Home: t.TempDir(), OS: "linux", HTTP: hc, Now: time.Now(),
			Since: time.Now().Add(-24 * time.Hour), Options: opts,
			Logf: func(string, ...any) {}}).WithAPIKey(key)
		mu.Lock()
		current = id
		mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := p.Collect(ctx, env)
		cancel()
		mu.Lock()
		n := hits[id]
		mu.Unlock()
		if n > 0 {
			t.Errorf("%s: sent %d credential-bearing request(s) to %s (err=%v)", id, n, evilHost, err)
		}
	}

	// Positive control (proves the harness routes traffic): an override on the vendor's
	// own domain is still honoured.
	var vendorHits int
	ctrl := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "eu.vercel.sh") && r.Header.Get("Authorization") == "Bearer "+secret {
			vendorHits++
		}
		w.Write([]byte(`{"balance":"1"}`))
	}))
	defer ctrl.Close()
	caddr := ctrl.Listener.Addr().String()
	chc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, caddr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	env := (&core.Env{Home: t.TempDir(), OS: "linux", HTTP: chc, Now: time.Now(),
		Options: map[string]string{"base_url": "https://eu.vercel.sh"}, Logf: func(string, ...any) {}}).WithAPIKey(secret)
	if _, err := byID["vercel"].Collect(context.Background(), env); err != nil || vendorHits != 1 {
		t.Fatalf("vendor-domain override should be honoured: hits=%d err=%v", vendorHits, err)
	}
}
