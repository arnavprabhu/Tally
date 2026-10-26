package hyper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestHyper(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/credits" && r.Header.Get("Authorization") == "Bearer hk":
			io.WriteString(w, `{"balance":123.5}`)
		case r.URL.Path == "/" && r.Header.Get("Cookie") == "session=s":
			io.WriteString(w, `<a href="/teams/12345678-1234-1234-1234-123456789abc/dashboard"></a><h3>Hypercredits Available</h3><div class="x text-5xl font-bold"> 1,250.75 </div>`)
		default:
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	origin = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "hk"))
	if err != nil || *res.Limits[0].Limit != 123.5 {
		t.Fatal(err, res)
	}
	res, err = collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "session=s"))
	if err != nil || *res.Limits[0].Limit != 1250.75 {
		t.Fatal(err, res)
	}
}
