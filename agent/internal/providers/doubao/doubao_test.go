package doubao

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

func clearEnv(t *testing.T) {
	for _, k := range append(append(append([]string{}, akEnv...), skEnv...), regionEnv...) {
		t.Setenv(k, "")
	}
}

// Response shapes from CodexBar DoubaoUsageFetcher.swift (CodingPlanUsageResponse / AgentPlanUsageResponse).
func TestCodingAndAgentPlan(t *testing.T) {
	clearEnv(t)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"POST /": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("Action") {
			case "GetCodingPlanUsage":
				apitest.JSON(`{"Result":{"Status":"Running","UpdateTimestamp":1782000000,"QuotaUsage":[
					{"Level":"session","Percent":12.5,"ResetTimestamp":1782010000},
					{"Level":"weekly","Percent":40,"ResetTimestamp":1782500000},
					{"Level":"monthly","Percent":5}]}}`)(w, r)
			case "GetAFPUsage":
				apitest.JSON(`{"Result":{"AFPFiveHour":{"Quota":100,"Used":25,"ResetTime":1782010000000},"AFPDaily":{"Quota":10,"Used":1}}}`)(w, r)
			default:
				http.NotFound(w, r)
			}
		},
	})
	res := apitest.Collect(t, p(), s.Env("AKLTexampleAccessKey:secretKeyValue", nil))
	if l := apitest.Limit(res, "session"); l == nil || apitest.Val(l.UsedPercent) != 12.5 || l.ResetsAt == nil || l.ResetsAt.Unix() != 1782010000 {
		t.Fatalf("session = %+v", l)
	}
	if l := apitest.Limit(res, "weekly"); l == nil || apitest.Val(l.UsedPercent) != 40 {
		t.Fatalf("weekly = %+v", l)
	}
	if l := apitest.Limit(res, "agent_session"); l == nil || apitest.Val(l.UsedPercent) != 25 {
		t.Fatalf("agent = %+v", l)
	}
	if len(res.Limits) != 4 {
		t.Fatalf("limits = %+v", res.Limits)
	}
	a := res.Accounts[0]
	if a.PlanName != "Coding Plan" || strings.Contains(a.Label, "secret") {
		t.Fatalf("account = %+v", a)
	}
	auth := s.Requests[0].Header.Get("Authorization")
	if !strings.HasPrefix(auth, "HMAC-SHA256 Credential=AKLTexampleAccessKey/") || !strings.Contains(auth, "/cn-beijing/ark/request") ||
		!strings.Contains(auth, "SignedHeaders=content-type;host;x-content-sha256;x-date") || s.Requests[0].Header.Get("X-Date") == "" {
		t.Fatalf("auth = %q", auth)
	}
}

func TestSignDeterministic(t *testing.T) {
	u, _ := url.Parse(codingPlanURL)
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	a := Sign("POST", u, nil, "AK", "SK", "cn-beijing", now)
	b := Sign("POST", u, nil, "AK", "SK", "cn-beijing", now)
	c := Sign("POST", u, nil, "AK", "SK2", "cn-beijing", now)
	if a["Authorization"] != b["Authorization"] || a["Authorization"] == c["Authorization"] {
		t.Fatal("signature not deterministic / not secret-dependent")
	}
	if a["X-Date"] != "20261026T120000Z" || a["X-Content-Sha256"] != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("headers = %v", a)
	}
	if got := canonicalQuery(u.Query()); got != "Action=GetCodingPlanUsage&Version=2024-01-01" {
		t.Fatalf("canonical query = %s", got)
	}
}

func TestArkKeyRejected(t *testing.T) {
	clearEnv(t)
	s := apitest.NewServer(t, nil)
	env := s.Env("ark-api-key-without-colon", nil)
	if p().Detect(env) {
		t.Fatal("an Ark API key alone should not be detected")
	}
	if _, err := p().Collect(t.Context(), env); err == nil {
		t.Fatal("expected error")
	}
}
