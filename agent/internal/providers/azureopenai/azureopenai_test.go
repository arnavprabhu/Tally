package azureopenai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestCollect(t *testing.T) {
	now := time.Date(2026, 10, 26, 15, 0, 0, 0, time.UTC)
	queries := 0
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tenant-1/oauth2/v2.0/token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != "s3cret" || r.Form.Get("grant_type") != "client_credentials" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"access_token":"az-token","expires_in":3599}`)
		case strings.HasPrefix(r.URL.Path, "/subscriptions/sub-123/providers/Microsoft.CostManagement/query"):
			queries++
			if r.Header.Get("Authorization") != "Bearer az-token" {
				w.WriteHeader(403)
				return
			}
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(b, &body)
			if body["type"] != "ActualCost" {
				w.WriteHeader(400)
				return
			}
			cols := `"columns":[{"name":"Cost","type":"Number"},{"name":"UsageDate","type":"Number"},{"name":"ServiceName","type":"String"},{"name":"Meter","type":"String"},{"name":"Currency","type":"String"}]`
			if r.URL.Query().Get("page") == "" {
				fmt.Fprintf(w, `{"properties":{"nextLink":"%s/subscriptions/sub-123/providers/Microsoft.CostManagement/query?api-version=2023-11-01&page=2",%s,"rows":[
					[1.5,20261025,"Cognitive Services","gpt-4o-0806 Inp glbl Tokens","USD"],
					[9.0,20261025,"Virtual Machines","D2s v3","USD"]]}}`, srvURL, cols)
				return
			}
			fmt.Fprintf(w, `{"properties":{"nextLink":null,%s,"rows":[[0.25,20261026,"Foundry Models","gpt-4o-0806 Inp glbl Tokens","USD"]]}}`, cols)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	loginBase, mgmtBase = srv.URL, srv.URL

	t.Setenv("AZURE_TENANT_ID", "")
	t.Setenv("AZURE_CLIENT_ID", "")
	t.Setenv("AZURE_SUBSCRIPTION_ID", "")
	t.Setenv("AZURE_CLIENT_SECRET", "")
	env := (&core.Env{Now: now, HTTP: srv.Client(), Options: map[string]string{
		"tenant_id": "tenant-1", "client_id": "app-1", "subscription_id": "sub-123"}}).WithAPIKey("s3cret")
	p := &Provider{}
	if !p.Detect(env) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, e := range res.Events {
		if e.Source != core.SourceBillingAPI || e.AccountKey != res.Accounts[0].AccountKey {
			t.Fatalf("event: %+v", e)
		}
		total += e.CostUSD
	}
	if len(res.Events) != 2 || total != 1.75 || !res.Replace {
		t.Fatalf("events %d total %v", len(res.Events), total)
	}
	if !res.Events[0].Time.Equal(time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("day: %v", res.Events[0].Time)
	}
	env.Now = now.Add(time.Hour)
	if _, err := p.Collect(context.Background(), env); err != nil || queries != 2 {
		t.Fatalf("throttle: queries=%d err=%v", queries, err)
	}
}

func TestDetectNeedsAllFields(t *testing.T) {
	for _, k := range []string{"AZURE_TENANT_ID", "AZURE_CLIENT_ID", "AZURE_SUBSCRIPTION_ID", "AZURE_CLIENT_SECRET"} {
		t.Setenv(k, "")
	}
	env := (&core.Env{Options: map[string]string{"tenant_id": "t", "client_id": "c"}}).WithAPIKey("s")
	if (&Provider{}).Detect(env) {
		t.Fatal("detect without subscription/scope")
	}
}
