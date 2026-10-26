package codebuff

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestCodebuffSessionFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	p := filepath.Join(home, ".config", "manicode", "credentials.json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte(`{"default":{"authToken":"sess-1","email":"x"}}`), 0o600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sess-1" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/usage":
			io.WriteString(w, `{"usage":250,"quota":1000,"remainingBalance":750,"next_quota_reset":"2026-11-01T00:00:00Z"}`)
		case "/api/user/subscription":
			io.WriteString(w, `{"subscription":{"displayName":"Pro","status":"active"},"rateLimit":{"weeklyUsed":30,"weeklyLimit":120},"email":"me@cb.dev"}`)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(home, srv.Client(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "me@cb.dev" || res.Accounts[0].PlanName != "Pro" || *res.Limits[0].UsedPercent != 25 || *res.Limits[1].UsedPercent != 25 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
}
