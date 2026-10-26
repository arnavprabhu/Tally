package deepseek

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Balance fixture from CodexBar docs/deepseek.md; usage fixtures adapted from
// Tests/CodexBarTests/DeepSeekUsageCostParserTests.swift (by-api-key payloads).
const balanceJSON = `{"is_available":true,"balance_infos":[
 {"currency":"CNY","total_balance":"110.00","granted_balance":"10.00","topped_up_balance":"100.00"},
 {"currency":"USD","total_balance":"50.00","granted_balance":"10.00","topped_up_balance":"40.00"}]}`

func TestBalancePrefersUSD(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/user/balance": apitest.JSON(balanceJSON)})
	res := apitest.Collect(t, p(), s.Env("sk-deepseek-123456", nil))
	l := apitest.Limit(res, "credits")
	if l == nil || apitest.Val(l.Limit) != 50 || l.Unit != "usd" || !strings.Contains(l.Label, "paid $40.00") {
		t.Fatalf("limit = %+v", l)
	}
	if res.Accounts[0].Label != "key …3456" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}

func TestBalanceCNYConverted(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/user/balance": apitest.JSON(
		`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"100.00","granted_balance":"0.00","topped_up_balance":"100.00"}]}`)})
	res := apitest.Collect(t, p(), s.Env("sk-deepseek-123456", nil))
	l := apitest.Limit(res, "credits")
	if l == nil || !apitest.Near(apitest.Val(l.Limit), 14) || !strings.Contains(l.Label, "¥100.00 CNY") {
		t.Fatalf("limit = %+v", l)
	}
}

func TestPlatformUsage(t *testing.T) {
	day := time.Now().UTC().Truncate(24 * time.Hour).Unix()
	ds := strconv.FormatInt(day, 10)
	amount := `{"code":0,"data":{"biz_data":{"series":[{"api_key":{"name":"main","tracking_id":"key-1"},"model":"deepseek-chat",
	 "buckets":[{"time":` + ds + `,"usage":{"PROMPT_CACHE_HIT_TOKEN":"100","PROMPT_CACHE_MISS_TOKEN":50,"RESPONSE_TOKEN":25,"REQUEST":2}}]}]}}}`
	cost := `{"code":0,"data":{"biz_code":0,"biz_data":{"data":[{"currency":"USD","series":[{"api_key":"key-1","model":"deepseek-chat",
	 "buckets":[{"time":` + ds + `,"cost":"0.12"}]}]}]}}}`
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/user/balance":                   apitest.JSON(balanceJSON),
		"/api/v0/usage/by_api_key/amount": apitest.JSON(amount),
		"/api/v0/usage/by_api_key/cost":   apitest.JSON(cost),
	})
	res := apitest.Collect(t, p(), s.Env("sk-deepseek-123456", map[string]string{"platform_token": "user-token"}))
	if len(res.Events) != 1 {
		t.Fatalf("events = %+v", res.Events)
	}
	e := res.Events[0]
	if e.Model != "deepseek-chat" || e.Tokens.CacheRead != 100 || e.Tokens.Input != 50 || e.Tokens.Output != 25 ||
		e.Requests != 2 || !apitest.Near(e.CostUSD, 0.12) || e.Source != core.SourceBillingAPI || e.Time.Unix() != day {
		t.Fatalf("event = %+v", e)
	}
	seen := s.Seen("/api/v0/usage/by_api_key/amount")[0]
	if seen.Header.Get("x-client-platform") != "web" || !strings.Contains(seen.Query, "tz=0") {
		t.Fatalf("request = %+v", seen)
	}
}

func TestPlatformExpired(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/api/v0/usage/by_api_key/amount": apitest.JSON(`{"code":40003,"msg":"expired"}`),
	})
	_, err := p().Collect(t.Context(), s.Env("", map[string]string{"platform_token": "tok"}))
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}
