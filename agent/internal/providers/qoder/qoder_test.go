package qoder

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	kit "github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit"
	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

const body = `{"totalQuota":{"quotaSummary":{"usedValue":120,"limitValue":500,"remainingValue":380,"usagePercentage":24,"unit":"credits"}},
 "sharedQuota":{"quota_summary":{"used_value":30,"limit_value":100}},"nextResetAt":1793577600000}`

func TestFetchAndParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "sess=1" || r.URL.Path != "/api/v2/me/usages/big_model_credits" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	env := kittest.Env(t, t.TempDir())
	res, err := fetch(context.Background(), env, srv.URL, "sess=1")
	if err != nil {
		t.Fatal(err)
	}
	l := res.Limits[0]
	// shared quota merged → provided percentage ignored, 150/600 = 25%
	if *l.Used != 150 || *l.Limit != 600 || *l.UsedPercent != 25 || l.ResetsAt == nil {
		t.Errorf("limit %+v", l)
	}
	if _, err := fetch(context.Background(), env, srv.URL, "bad=1"); err == nil {
		t.Error("expected auth error")
	}
}

func TestOrigin(t *testing.T) {
	env := kittest.Env(t, t.TempDir())
	if o := origin(env, kit.ParseCookieInput("a=b")); o != "https://qoder.com" {
		t.Error(o)
	}
	if o := origin(env, kit.ParseCookieInput(`curl 'https://qoder.com.cn/account/usage' -H 'Cookie: a=b'`)); o != "https://qoder.com.cn" {
		t.Error(o)
	}
}
