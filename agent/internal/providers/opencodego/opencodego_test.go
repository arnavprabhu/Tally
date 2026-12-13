package opencodego

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

// serveGoAPI routes /v1/usage and /v1/models to the given bodies and points the
// provider's URLs at it.
func serveGoAPI(t *testing.T, usage, models string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/models"):
			_, _ = w.Write([]byte(models))
		default:
			if r.Header.Get("Authorization") != "Bearer go-key-123" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(usage))
		}
	}))
	t.Cleanup(srv.Close)
	oldUsage, oldModels := usageURL, modelsURL
	usageURL, modelsURL = srv.URL+"/v1/usage", srv.URL+"/v1/models"
	t.Cleanup(func() { usageURL, modelsURL = oldUsage, oldModels })
}

func TestCollect(t *testing.T) {
	dir := t.TempDir()
	env := kittest.Env(t, dir)
	env.Options["db_path"] = kittest.OpenCodeFixture(t, dir)
	// Shape of the official GET /inference/go/v1/usage response.
	serveGoAPI(t,
		`{"usage":{"rolling":{"status":"ok","percent":12.5,"resetsAt":"2026-10-30T05:00:00Z"},"weekly":{"status":"rate-limited","percent":100,"resetsAt":"2026-10-30T00:00:00Z"},"monthly":{"status":"ok","percent":40,"resetsAt":"2026-11-01T00:00:00Z"}}}`,
		`{"data":[{"id":"glm-5","canonical_id":"zhipuai/glm-5","cost":{"text":{"input":{"price":2,"cache":{"read":0.2}},"output":{"price":10}}}}]}`)

	p := provider{}
	if !p.Detect(env) {
		t.Fatal("not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 || res.Events[0].Model != "glm-5" || res.Events[0].CostUSD != 0.01 {
		t.Fatalf("events %+v", res.Events)
	}
	want := map[string]float64{"session": 12.5, "weekly": 100, "monthly": 40}
	if len(res.Limits) != 3 {
		t.Fatalf("limits %+v", res.Limits)
	}
	for _, l := range res.Limits {
		if *l.UsedPercent != want[l.Window] {
			t.Errorf("%s = %v", l.Window, *l.UsedPercent)
		}
		if l.ResetsAt == nil {
			t.Errorf("%s: missing resetsAt", l.Window)
		}
		if l.Window == "weekly" && !strings.Contains(l.Label, "rate-limited") {
			t.Errorf("weekly label %q should mention rate-limited", l.Label)
		}
	}
	if len(res.Accounts) != 1 || res.Accounts[0].PlanName != "OpenCode Go" {
		t.Errorf("accounts %+v", res.Accounts)
	}
}

func TestLiveModelPrices(t *testing.T) {
	dir := t.TempDir()
	env := kittest.Env(t, dir)
	db := filepath.Join(dir, "opencode.db")
	ms := kittest.Ms(kittest.Now.Add(-time.Hour))
	row := func(id, model string, tokens string, at int64) string {
		return fmt.Sprintf(`INSERT INTO message VALUES (%q,'s1',%d,%d,'{"role":"assistant","providerID":"opencode-go","modelID":%q,"cost":0,"time":{"created":%d},"tokens":%s}')`, id, at, at, model, at, tokens)
	}
	stmts := append([]string{}, kittest.OpenCodeSchema...)
	stmts = append(stmts,
		`INSERT INTO session VALUES ('s1','/Users/x/proj')`,
		row("m1", "brand-new", `{"input":1000000,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}`, ms),
		row("m2", "brand-new", `{"input":0,"output":0,"reasoning":0,"cache":{"read":1000000,"write":0}}`, ms+1000),
		// Canonical id fallback: this model id is only listed as a canonical alias.
		row("m3", "brand-new-1017", `{"input":1000000,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}`, ms+2000),
		`INSERT INTO credential VALUES ('c1','opencode-go','Go','{"type":"key","key":"go-key-123"}',NULL,NULL,1,1,1)`,
	)
	kittest.SQL(t, db, stmts...)
	env.Options["db_path"] = db
	serveGoAPI(t, `{"usage":{}}`,
		`{"data":[{"id":"brand-new","canonical_id":"vendor/brand-new-1017","cost":{"text":{"input":{"price":2,"cache":{"read":0.5}},"output":{"price":10}}}}]}`)

	res, err := (provider{}).Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 3 {
		t.Fatalf("events %+v", res.Events)
	}
	want := []float64{2, 0.5, 2} // 1M input @ $2/M, 1M cache read @ $0.5/M, canonical alias
	for i, w := range want {
		if got := res.Events[i].CostUSD; got < w-1e-9 || got > w+1e-9 {
			t.Errorf("event %d: cost %v, want %v", i, got, w)
		}
	}
}

func TestCollectT3Instance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("OPENCODE_DB", "")
	env := kittest.Env(t, home)
	kittest.Write(t, filepath.Join(home, ".t3", "userdata", "settings.json"), `{
	  "providerInstances": {
	    "opencode_go_2": {"driver": "opencode", "environment": [
	      {"name": "XDG_DATA_HOME", "value": "~/.local/share/opencode-go2"}
	    ]}
	  }
	}`)
	kittest.OpenCodeFixture(t, filepath.Join(home, ".local", "share", "opencode-go2", "opencode"))
	serveGoAPI(t,
		`{"usage":{"rolling":{"status":"ok","percent":10},"weekly":{"status":"ok","percent":20},"monthly":{"status":"ok","percent":30}}}`,
		`{"data":[{"id":"glm-5","cost":{"text":{"input":{"price":2},"output":{"price":10}}}}]}`)

	p := provider{}
	if !p.Detect(env) {
		t.Fatal("T3 Code instance data home not detected")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 || res.Events[0].Model != "glm-5" || res.Events[0].CostUSD != 0.01 {
		t.Fatalf("events %+v", res.Events)
	}
	if len(res.Limits) != 3 || len(res.Accounts) != 1 {
		t.Fatalf("limits %+v accounts %+v", res.Limits, res.Accounts)
	}

	// t3=off returns to the default data home only.
	env.Options["t3"] = "off"
	if p.Detect(env) {
		t.Error("detected with t3=off and no default DB")
	}
}

func TestLegacyAuthJSONInT3Instance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("OPENCODE_DB", "")
	kittest.Write(t, filepath.Join(home, ".t3", "userdata", "settings.json"), `{
	  "providerInstances": {
	    "opencode_go_2": {"driver": "opencode", "environment": [
	      {"name": "XDG_DATA_HOME", "value": "~/go2data"}
	    ]}
	  }
	}`)
	kittest.Write(t, filepath.Join(home, "go2data", "opencode", "auth.json"), `{"opencode-go":{"type":"api","key":"legacy-go2"}}`)
	env := kittest.Env(t, home)
	if tok, explicit := resolveToken(context.Background(), env); tok != "legacy-go2" || explicit {
		t.Errorf("token %q %v", tok, explicit)
	}
	if !(provider{}).Detect(env) {
		t.Error("legacy key in a T3 instance should detect")
	}
}

func TestLegacyAuthJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	kittest.Write(t, filepath.Join(home, ".local", "share", "opencode", "auth.json"), `{"opencode-go":{"type":"api","key":"legacy-key"},"openai":{"type":"oauth","access":"x"}}`)
	env := kittest.Env(t, home)
	if tok, explicit := resolveToken(context.Background(), env); tok != "legacy-key" || explicit {
		t.Errorf("token %q %v", tok, explicit)
	}
	if !(provider{}).Detect(env) {
		t.Error("legacy key should detect")
	}
}

// A catalog price change must only affect usage from the moment it is seen: rows that
// were already priced keep their rate on every later sync, and a failed catalog fetch
// doesn't change anything either.
func TestLivePriceChangeKeepsOldUsage(t *testing.T) {
	dir := t.TempDir()
	env := kittest.Env(t, dir)
	env.StateDir = filepath.Join(dir, "state")
	db := filepath.Join(dir, "opencode.db")
	row := func(id string, at time.Time) string {
		ms := kittest.Ms(at)
		return fmt.Sprintf(`INSERT INTO message VALUES (%q,'s1',%d,%d,'{"role":"assistant","providerID":"opencode-go","modelID":"brand-new","cost":0,"time":{"created":%d},"tokens":{"input":1000000,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}}')`, id, ms, ms, ms)
	}
	stmts := append([]string{}, kittest.OpenCodeSchema...)
	stmts = append(stmts, `INSERT INTO session VALUES ('s1','/Users/x/proj')`, row("m1", kittest.Now.Add(-time.Hour)))
	kittest.SQL(t, db, stmts...)
	env.Options["db_path"] = db
	catalog := func(price string) string {
		return `{"data":[{"id":"brand-new","cost":{"text":{"input":{"price":` + price + `},"output":{"price":10}}}}]}`
	}
	costs := func() []float64 {
		t.Helper()
		res, err := (provider{}).Collect(context.Background(), env)
		if err != nil {
			t.Fatal(err)
		}
		var out []float64
		for _, e := range res.Events {
			out = append(out, e.CostUSD)
		}
		return out
	}
	eq := func(got []float64, want ...float64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] < want[i]-1e-9 || got[i] > want[i]+1e-9 {
				return false
			}
		}
		return true
	}

	serveGoAPI(t, `{"usage":{}}`, catalog("1"))
	if got := costs(); !eq(got, 1) {
		t.Fatalf("first sync: %v, want [1]", got)
	}

	// A week later the catalog halves the price and there is one new message.
	env.Now = kittest.Now.Add(7 * 24 * time.Hour)
	kittest.SQL(t, db, row("m2", env.Now.Add(-time.Minute)))
	serveGoAPI(t, `{"usage":{}}`, catalog("0.5"))
	if got := costs(); !eq(got, 1, 1) {
		// m2 predates the sync that first saw the new price, so it is still $1.
		t.Fatalf("sync that sees the change: %v, want [1 1]", got)
	}
	env.Now = env.Now.Add(time.Hour)
	kittest.SQL(t, db, row("m3", env.Now.Add(-time.Minute)))
	if got := costs(); !eq(got, 1, 1, 0.5) {
		t.Fatalf("after the change: %v, want [1 1 0.5]", got)
	}

	// Catalog unreachable: the journal still answers, nothing is re-priced.
	modelsURL = "http://127.0.0.1:1/v1/models"
	if got := costs(); !eq(got, 1, 1, 0.5) {
		t.Fatalf("catalog down: %v, want [1 1 0.5]", got)
	}
}
