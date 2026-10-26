package gitkraken

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestGitKraken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("gk-org-id") != "org1" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, `{"data":{"used":25,"limit":100,"resetsOn":"2026-11-02T00:00:00Z","organization":{"used":300,"limit":-1},"sharedUsed":10}}`)
	}))
	defer srv.Close()
	apiURL = srv.URL
	env := idekit.TestEnv(t.TempDir(), srv.Client(), "Bearer tok")
	env.Options["org"] = "org1"
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if *res.Limits[0].UsedPercent != 25 || res.Limits[1].Limit != nil || *res.Limits[1].Used != 300 {
		t.Fatalf("%+v", res.Limits)
	}
}
