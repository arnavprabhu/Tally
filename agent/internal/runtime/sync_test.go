package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/cache"
	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/state"
	"github.com/arnavprabhu/tally/agent/internal/upload"
)

type fakeProv struct {
	id      string
	kinds   []core.Kind
	envKeys []string
	on      bool
	detect  func(*core.Env) bool
	collect func(context.Context, *core.Env) (*core.Result, error)
}

func (f *fakeProv) Info() core.Info {
	mu.Lock()
	defer mu.Unlock()
	return core.Info{ID: f.id, Name: f.id, Kinds: f.kinds, EnvKeys: f.envKeys, DefaultOn: f.on, Rescan: fakeRescan}
}
func (f *fakeProv) Detect(e *core.Env) bool { return f.detect(e) }
func (f *fakeProv) Collect(ctx context.Context, e *core.Env) (*core.Result, error) {
	return f.collect(ctx, e)
}

var (
	fakeNow    = time.Date(2026, 10, 26, 16, 30, 0, 0, time.UTC)
	logDir     string
	parses     int
	sawKey     string
	sawSince   time.Time
	fakeRescan int
	apiTotals  int64 = 100
	mu         sync.Mutex
)

func init() {
	core.Register(&fakeProv{id: "zzlogs", kinds: []core.Kind{core.KindLocalLogs}, on: true,
		detect: func(*core.Env) bool { return logDir != "" },
		collect: func(_ context.Context, env *core.Env) (*core.Result, error) {
			mu.Lock()
			sawSince = env.Since
			mu.Unlock()
			var all []core.UsageEvent
			files, _ := filepath.Glob(filepath.Join(logDir, "*.log"))
			sort.Strings(files)
			for _, f := range files {
				evs, err := env.Cache.Events(f, func() ([]core.UsageEvent, error) {
					mu.Lock()
					parses++
					mu.Unlock()
					b, _ := os.ReadFile(f)
					var out []core.UsageEvent
					for i, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
						if line == "" {
							continue
						}
						out = append(out, core.UsageEvent{
							AccountKey: "acct1", Model: "claude-sonnet-4-5", Project: "/home/me/Tally",
							Time:   fakeNow.Add(-time.Duration(i) * time.Minute),
							Tokens: core.Tokens{Input: 100, Output: 10}, Requests: 1,
							// Same message appears in two files (resumed session) → dedupe.
							DedupeKey: line,
						})
					}
					return out, nil
				})
				if err != nil {
					return nil, err
				}
				all = append(all, evs...)
			}
			pct := 42.5
			reset := fakeNow.Add(90 * time.Minute)
			return &core.Result{
				Accounts: []core.Account{{AccountKey: "acct1", Label: "me@x.com", PlanName: "Max 20x", BillingMode: core.BillingSubscription, PlanMonthlyUSD: core.F64(200)}},
				Events:   all,
				Limits:   []core.Limit{{AccountKey: "acct1", Window: "session", Label: "5-hour", UsedPercent: &pct, Unit: "percent", ResetsAt: &reset}},
			}, nil
		}})
	core.Register(&fakeProv{id: "zzapi", kinds: []core.Kind{core.KindAPIKey}, envKeys: []string{"ZZAPI_KEY"}, on: true,
		detect: func(e *core.Env) bool { return e.APIKey() != "" },
		collect: func(_ context.Context, env *core.Env) (*core.Result, error) {
			mu.Lock()
			sawKey = env.APIKey()
			v := apiTotals
			mu.Unlock()
			return &core.Result{Replace: true, Events: []core.UsageEvent{{
				Model: "gpt-5", Time: fakeNow.Truncate(time.Hour), Source: core.SourceBillingAPI,
				Tokens: core.Tokens{Input: v}, Requests: 1, CostUSD: 1.5,
			}}}, nil
		}})
	core.Register(&fakeProv{id: "zzpanic", kinds: []core.Kind{core.KindLocalAuth}, on: true,
		detect:  func(*core.Env) bool { return true },
		collect: func(context.Context, *core.Env) (*core.Result, error) { panic("boom") }})
	core.Register(&fakeProv{id: "zzoff", kinds: []core.Kind{core.KindLocalLogs}, on: false,
		detect: func(*core.Env) bool { return true },
		collect: func(context.Context, *core.Env) (*core.Result, error) {
			return nil, errors.New("disabled provider must not run")
		}})
}

type ingestServer struct {
	mu     sync.Mutex
	bodies [][]byte
	status int
}

func (s *ingestServer) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ingest" || r.Method != http.MethodPost {
			w.WriteHeader(404)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tly_test" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"bad token"}`)
			return
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "tally-agent/0.1.0 (") {
			t.Errorf("UA %q", r.Header.Get("User-Agent"))
		}
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, b)
		st := s.status
		s.mu.Unlock()
		if st != 0 {
			w.WriteHeader(st)
			return
		}
		io.WriteString(w, `{"ok":true,"accepted":{"usage":1,"limits":1},"server_time":"2026-10-26T16:30:00Z"}`)
	})
}

func (s *ingestServer) last(t *testing.T) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) == 0 {
		t.Fatal("no ingest call")
	}
	var m map[string]any
	if err := json.Unmarshal(s.bodies[len(s.bodies)-1], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func keysOf(m map[string]any) string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return strings.Join(k, ",")
}

func TestSyncEndToEnd(t *testing.T) {
	logDir = t.TempDir()
	os.WriteFile(filepath.Join(logDir, "a.log"), []byte("m1\nm2\nm3\n"), 0o644)
	os.WriteFile(filepath.Join(logDir, "b.log"), []byte("m1\n"), 0o644) // duplicate of a.log's m1
	t.Setenv("ZZAPI_KEY", "env-key")
	t.Setenv("TALLY_SERVER", "")
	t.Setenv("TALLY_TOKEN", "")

	is := &ingestServer{}
	srv := httptest.NewServer(is.handler(t))
	defer srv.Close()

	cfg, _ := config.LoadFrom(filepath.Join(t.TempDir(), "config.json"))
	cfg.Token, cfg.DeviceID = "tly_test", "dev1"
	cfg.Provider("zzapi").APIKey = "config-key"
	st, _ := state.New(t.TempDir())
	fc := cache.Open(st.Path("filecache.gob"), "0.1.0")
	rt := &Runtime{Cfg: cfg, Store: st, Cache: fc, Version: "0.1.0", Server: srv.URL, Now: func() time.Time { return fakeNow }}

	res, err := rt.Sync(context.Background(), SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sawKey != "config-key" {
		t.Fatalf("api key resolution: %q", sawKey)
	}
	if !sawSince.Equal(fakeNow.Add(-FirstLookback)) {
		t.Fatalf("first-run since = %v", sawSince)
	}
	// Summary: panic recovered, disabled provider skipped.
	ids := map[string]state.ProviderSummary{}
	for _, p := range res.Summary.Providers {
		ids[p.ID] = p
	}
	if _, ok := ids["zzoff"]; ok {
		t.Fatal("disabled provider ran")
	}
	if !strings.Contains(ids["zzpanic"].Error, "panic") {
		t.Fatalf("panic not recovered: %+v", ids["zzpanic"])
	}
	if ids["zzlogs"].Events != 3 {
		t.Fatalf("dedupe across files: events=%d", ids["zzlogs"].Events)
	}

	body := is.last(t)
	if got := keysOf(body); got != "accounts,agent_version,device,limits,usage" {
		t.Fatalf("payload keys %s", got)
	}
	if keysOf(body["device"].(map[string]any)) != "arch,hostname,os" {
		t.Fatalf("device keys %v", body["device"])
	}
	usage := body["usage"].([]any)
	// zzlogs: 3 events, all at 16:30/16:29/16:28 → 1 bucket; zzapi: 1 bucket.
	if len(usage) != 2 {
		t.Fatalf("usage rows %d: %v", len(usage), usage)
	}
	wantRowKeys := "account_key,cache_read_tokens,cache_write_tokens,cost_usd,hour,input_tokens,model,output_tokens,project,provider,reasoning_tokens,requests,source"
	var logsRow map[string]any
	for _, u := range usage {
		r := u.(map[string]any)
		if keysOf(r) != wantRowKeys {
			t.Fatalf("row keys %s", keysOf(r))
		}
		if r["provider"] == "zzlogs" {
			logsRow = r
		}
	}
	if logsRow["hour"] != "2026-10-26T16:00:00Z" || logsRow["project"] != "Tally" || logsRow["input_tokens"].(float64) != 300 ||
		logsRow["requests"].(float64) != 3 || logsRow["source"] != "local_log" || logsRow["account_key"] != "acct1" {
		t.Fatalf("logs row %v", logsRow)
	}
	// cost computed from pricing: 300*3e-6 + 30*1.5e-5
	if c := logsRow["cost_usd"].(float64); c < 0.001349 || c > 0.001351 {
		t.Fatalf("cost %v", c)
	}
	lim := body["limits"].([]any)[0].(map[string]any)
	if keysOf(lim) != "account_key,label,limit,provider,resets_at,unit,used,used_percent,window" ||
		lim["resets_at"] != "2026-10-26T18:00:00Z" || lim["used_percent"].(float64) != 42.5 || lim["provider"] != "zzlogs" {
		t.Fatalf("limit %v", lim)
	}
	acct := body["accounts"].([]any)[0].(map[string]any)
	if acct["provider"] != "zzlogs" || acct["label"] != "me@x.com" || acct["plan_monthly_usd"].(float64) != 200 || acct["billing_mode"] != "subscription" {
		t.Fatalf("account %v", acct)
	}

	// Second run: nothing changed → no usage rows, but limits + accounts still sent; cache hit.
	parsesBefore := parses
	res, err = rt.Sync(context.Background(), SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	body = is.last(t)
	if n := len(body["usage"].([]any)); n != 0 {
		t.Fatalf("unchanged sync uploaded %d rows", n)
	}
	if len(body["limits"].([]any)) != 1 || len(body["accounts"].([]any)) != 1 {
		t.Fatal("limits/accounts must always be sent")
	}
	if parses != parsesBefore {
		t.Fatalf("file cache miss on unchanged files (%d → %d)", parsesBefore, parses)
	}
	// Re-run since moves forward (last success - overlap).
	if !sawSince.Equal(fakeNow.Add(-RerunOverlap)) {
		t.Fatalf("rerun since = %v", sawSince)
	}

	// A provider that starts reading data it used to miss (Info.Rescan bumped) re-reads
	// the whole first-run window once, then goes back to incremental runs.
	mu.Lock()
	fakeRescan = 1
	mu.Unlock()
	if _, err = rt.Sync(context.Background(), SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if !sawSince.Equal(fakeNow.Add(-FirstLookback)) {
		t.Fatalf("rescan since = %v", sawSince)
	}
	if n := len(is.last(t)["usage"].([]any)); n != 0 {
		t.Fatalf("rescan of unchanged data uploaded %d rows", n)
	}
	if _, err = rt.Sync(context.Background(), SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if !sawSince.Equal(fakeNow.Add(-RerunOverlap)) {
		t.Fatalf("after rescan since = %v", sawSince)
	}

	// Vendor total changes (Replace) → exactly that row re-sent with the new absolute value.
	mu.Lock()
	apiTotals = 70
	mu.Unlock()
	if _, err = rt.Sync(context.Background(), SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	usage = is.last(t)["usage"].([]any)
	if len(usage) != 1 || usage[0].(map[string]any)["input_tokens"].(float64) != 70 || usage[0].(map[string]any)["source"] != "billing_api" {
		t.Fatalf("replace row %v", usage)
	}

	// Server failure → rows stay pending and are re-sent next time.
	os.WriteFile(filepath.Join(logDir, "c.log"), []byte("m9\n"), 0o644)
	is.status = 500
	rt.Client = upload.New(srv.URL, "tly_test", UserAgent("0.1.0"))
	rt.Client.Retries = 0
	if _, err = rt.Sync(context.Background(), SyncOptions{}); err == nil {
		t.Fatal("expected upload error")
	}
	is.status = 0
	if _, err = rt.Sync(context.Background(), SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	usage = is.last(t)["usage"].([]any)
	if len(usage) != 1 || usage[0].(map[string]any)["input_tokens"].(float64) != 400 {
		t.Fatalf("pending row not re-sent: %v", usage)
	}

	// Bad token → ErrUnauthorized.
	cfg.Token = "tly_wrong"
	rt.Client = nil
	if _, err = rt.Sync(context.Background(), SyncOptions{Full: true}); !errors.Is(err, upload.ErrUnauthorized) {
		t.Fatalf("want ErrUnauthorized, got %v", err)
	}

	// Dry run builds a payload without uploading or persisting.
	n := len(is.bodies)
	dr, err := rt.Sync(context.Background(), SyncOptions{DryRun: true, Full: true, Providers: []string{"zzlogs"}})
	if err != nil || dr.Payload == nil || len(dr.Payload.Usage) != 1 || len(is.bodies) != n {
		t.Fatalf("dry run: %v %+v", err, dr)
	}
}
