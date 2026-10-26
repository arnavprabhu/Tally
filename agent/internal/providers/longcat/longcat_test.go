package longcat

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Envelope shapes from CodexBar Resources/Plugins/longcat.js / LongCatProviderTests.swift.
func TestTokenPackAndFuel(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/user-current":                             apitest.JSON(`{"code":0,"data":{"id":42,"name":"Cat Org"}}`),
		"POST /api/pay/quota/metering/token-packs/summary": apitest.JSON(`{"code":0,"data":{"currentLot":{"status":"ACTIVE","totalToken":"1000000","consumedToken":250000}}}`),
		"/api/lc-platform/v1/pending-fuel-packages": apitest.JSON(`{"code":200,"data":{"totalQuota":500000,"list":[
			{"availableToken":100000,"expireTime":"2026-12-01 00:00:00"},{"availableToken":200000,"expireTime":1798761600}]}}`),
	})
	res := apitest.Collect(t, p(), s.Env("passport_token_key=abc; _lxsdk=1", nil))
	tp := apitest.Limit(res, "token_pack")
	if tp == nil || apitest.Val(tp.UsedPercent) != 25 {
		t.Fatalf("token pack = %+v", tp)
	}
	fp := apitest.Limit(res, "fuel_pack")
	if fp == nil || apitest.Val(fp.Used) != 200000 || fp.ResetsAt == nil {
		t.Fatalf("fuel = %+v", fp)
	}
	if res.Accounts[0].Label != "Cat Org" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
	if c := s.Requests[0].Header.Get("Cookie"); !strings.Contains(c, "passport_token_key=abc") {
		t.Fatalf("cookie = %q", c)
	}
}

func TestTokenUsageFallback(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v1/user-current":                             apitest.JSON(`{"code":0,"data":{"nickName":"me"}}`),
		"POST /api/pay/quota/metering/token-packs/summary": apitest.JSON(`{"code":0,"data":{}}`),
		"/api/lc-platform/v1/tokenUsage":                   apitest.JSON(`{"code":0,"data":{"usage":{"totalToken":100,"availableToken":40}}}`),
	})
	res := apitest.Collect(t, p(), s.Env("a=b", nil))
	if tp := apitest.Limit(res, "token_pack"); tp == nil || apitest.Val(tp.UsedPercent) != 60 {
		t.Fatalf("token pack = %+v", tp)
	}
}

func TestExpired(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/api/v1/user-current": apitest.JSON(`{"code":401,"msg":"login"}`)})
	if _, err := p().Collect(t.Context(), s.Env("a=b", nil)); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}
