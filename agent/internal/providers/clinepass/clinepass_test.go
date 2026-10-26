package clinepass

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

func TestClinePassFromSessionFile(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".cline", "data", "settings", "providers.json")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(`{"providers":{"cline":{"settings":{"apiKey":"old","auth":{"accessToken":"tok","refreshToken":"r"}}}}}`), 0o600)
	t.Setenv("CLINE_PROVIDER_SETTINGS_PATH", "")
	t.Setenv("CLINE_DATA_DIR", "")
	t.Setenv("CLINE_DIR", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer workos:tok" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"success":true,"data":{"limits":[{"type":"five_hour","percentUsed":12.5,"resetsAt":"2026-10-26T18:00:00Z"},{"type":"weekly","percentUsed":40},{"type":"monthly","percentUsed":3},{"type":"other","percentUsed":1}]}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	env := idekit.TestEnv(home, srv.Client(), "")
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limits) != 3 || res.Limits[0].Window != "session" || *res.Limits[0].UsedPercent != 12.5 || res.Limits[0].ResetsAt == nil {
		t.Fatalf("%+v", res.Limits)
	}
	if tok, oauth := parseProvidersFile([]byte(`{"providers":{"cline":{"settings":{"apiKey":"k1"}}}}`)); tok != "k1" || oauth {
		t.Fatal(tok)
	}
}
