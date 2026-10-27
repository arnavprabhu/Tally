package cliagentkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPErrorOmitsBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad token sk-SECRET"}`))
	}))
	defer srv.Close()
	err := FetchJSON(context.Background(), nil, "GET", srv.URL, map[string]string{"Authorization": "Bearer sk-SECRET"}, nil, nil)
	if err == nil || !IsAuthError(err) {
		t.Fatalf("want auth error, got %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("error leaks response body: %v", err)
	}
}

func TestCrossHostRedirectNotFollowed(t *testing.T) {
	var got string
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Api-Key") + "|"
	}))
	defer evil.Close()
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/x?user=1", http.StatusFound)
	}))
	defer vendor.Close()
	err := FetchJSON(context.Background(), &http.Client{}, "GET", vendor.URL+"?user=me", map[string]string{"X-Api-Key": "secret"}, nil, nil)
	if err == nil {
		t.Fatal("expected refused redirect")
	}
	if got != "" {
		t.Fatalf("redirect target was contacted (header %q)", got)
	}
	if strings.Contains(err.Error(), "user=") {
		t.Fatalf("error leaks query: %v", err)
	}
}
