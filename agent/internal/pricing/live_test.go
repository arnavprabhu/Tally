package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

// source is a stand-in for LiteLLM's price list, served with an ETag.
type source struct {
	mu       sync.Mutex
	prices   map[string][2]float64 // model -> USD per million input/output tokens
	status   int
	requests int
	lastINM  string // If-None-Match of the last request
}

func (s *source) set(model string, in, out float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prices == nil {
		s.prices = map[string][2]float64{}
	}
	s.prices[model] = [2]float64{in, out}
}

func (s *source) drop(model string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.prices, model)
}

func (s *source) body() []byte {
	m := map[string]any{"sample_spec": map[string]any{"mode": "chat"}}
	for k, p := range s.prices {
		m[k] = map[string]any{
			"mode": "chat", "litellm_provider": "acme",
			"input_cost_per_token": p[0] / 1e6, "output_cost_per_token": p[1] / 1e6,
		}
	}
	b, _ := json.Marshal(m)
	return b
}

func (s *source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	s.lastINM = r.Header.Get("If-None-Match")
	if s.status != 0 {
		http.Error(w, "broken", s.status)
		return
	}
	b := s.body()
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(b))
	if s.lastINM == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", etag)
	_, _ = w.Write(b)
}

func (s *source) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.requests }

// newLive starts a source and a Live over a temp state dir, with the embedded table
// swapped for a small one (restored when the test ends).
func newLive(t *testing.T) (*Live, *source) {
	t.Helper()
	src := &source{}
	src.set("acme-large", 1, 5)
	src.set("acme-small", 0.1, 0.5)
	srv := httptest.NewServer(src)
	t.Cleanup(srv.Close)
	Use(&Table{Version: "seed", Generated: "2026-01-01T00:00:00Z",
		Models:  map[string]Price{"acme-large": {Input: 1e-6, Output: 5e-6}, "acme-small": {Input: 1e-7, Output: 5e-7}},
		Aliases: map[string]string{}})
	t.Cleanup(func() { UseLiveFile("") })
	return &Live{Dir: t.TempDir(), Builder: "1.0.0", URL: srv.URL}, src
}

var mtok = core.Tokens{Input: 1_000_000, Output: 1_000_000}

func wantCost(t *testing.T, model string, at time.Time, want float64) {
	t.Helper()
	if got := CostAt("", model, at, mtok); !approx(got, want) {
		t.Errorf("%s at %s: cost %g, want %g", model, at.Format(time.RFC3339), got, want)
	}
}

// The user's rule, for live prices: a price change reaches usage from the refresh that
// first saw it, and never usage from before, however often it is re-read.
func TestLiveRefreshDatesPriceChanges(t *testing.T) {
	l, src := newLive(t)
	ctx := context.Background()
	day := func(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, time.UTC) }

	// First refresh: same prices as the seed. Nothing is superseded; the override
	// models are new, so the table is saved.
	if _, err := l.Refresh(ctx, day(1, 0)); err != nil {
		t.Fatal(err)
	}
	wantCost(t, "acme-large", day(1, 1), 6)

	// Week 2: acme-large drops to $0.50/$4, acme-small leaves the list, acme-new appears.
	src.set("acme-large", 0.5, 4)
	src.drop("acme-small")
	src.set("acme-new", 2, 2)
	changed, err := l.Refresh(ctx, day(8, 0))
	if err != nil || !changed {
		t.Fatalf("refresh: changed=%v err=%v", changed, err)
	}
	check := func() {
		t.Helper()
		wantCost(t, "acme-large", day(7, 23), 6)   // used before the change: old price
		wantCost(t, "acme-large", day(8, 0), 4.5)  // from the refresh on: new price
		wantCost(t, "acme-large", day(20, 0), 4.5) //
		wantCost(t, "acme-small", day(7, 23), 0.6) // delisted: keeps its last price,
		wantCost(t, "acme-small", day(8, 1), 0.6)  // before and after
		wantCost(t, "acme-new", day(2, 0), 4)      // a new model's price covers its past
	}
	check()

	// Week 3: another change. Week 1 and week 2 usage keep their own prices.
	src.set("acme-large", 3, 9)
	if changed, err := l.Refresh(ctx, day(15, 0)); err != nil || !changed {
		t.Fatalf("refresh: changed=%v err=%v", changed, err)
	}
	wantCost(t, "acme-large", day(7, 23), 6)
	wantCost(t, "acme-large", day(14, 23), 4.5)
	wantCost(t, "acme-large", day(15, 0), 12)

	// A restart reads the saved table: same answers without the source.
	src.status = http.StatusInternalServerError
	UseLiveFile(l.Path())
	wantCost(t, "acme-large", day(7, 23), 6)
	wantCost(t, "acme-large", day(14, 23), 4.5)
	wantCost(t, "acme-large", day(15, 0), 12)
	wantCost(t, "acme-small", day(7, 23), 0.6)
	if v := Version(); v != l.Status().Table || v == "seed" {
		t.Errorf("active table %q, status says %q", v, l.Status().Table)
	}
}

func TestLiveRefreshIsCheapAndSafe(t *testing.T) {
	l, src := newLive(t)
	ctx := context.Background()
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := l.Refresh(ctx, t0); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(l.Path())
	version := Version()
	unchanged := func(when string) {
		t.Helper()
		if b, _ := os.ReadFile(l.Path()); string(b) != string(saved) || Version() != version {
			t.Errorf("%s: the table changed", when)
		}
	}

	// Within the interval: no request at all.
	if changed, err := l.Refresh(ctx, t0.Add(10*time.Minute)); changed || err != nil || src.count() != 1 {
		t.Errorf("early refresh: changed=%v err=%v requests=%d", changed, err, src.count())
	}
	// After it: a conditional request, answered 304; nothing is rewritten.
	if changed, err := l.Refresh(ctx, t0.Add(61*time.Minute)); changed || err != nil || src.count() != 2 || src.lastINM == "" {
		t.Errorf("conditional refresh: changed=%v err=%v requests=%d if-none-match=%q", changed, err, src.count(), src.lastINM)
	}
	unchanged("304")

	// Source down: an error, the table stays, and the retry comes sooner than the next
	// regular check but not at once.
	src.status = http.StatusBadGateway
	t1 := t0.Add(3 * time.Hour)
	if _, err := l.Refresh(ctx, t1); err == nil || l.Status().Error == "" {
		t.Errorf("failed fetch: err=%v status=%+v", err, l.Status())
	}
	unchanged("source down")
	n := src.count()
	if _, err := l.Refresh(ctx, t1.Add(5*time.Minute)); err != nil || src.count() != n {
		t.Errorf("retried too soon: err=%v requests=%d (was %d)", err, src.count(), n)
	}
	src.status = 0
	if _, err := l.Refresh(ctx, t1.Add(16*time.Minute)); err != nil || src.count() != n+1 || l.Status().Error != "" {
		t.Errorf("retry: err=%v requests=%d (was %d) status=%+v", err, src.count(), n, l.Status())
	}
	unchanged("recovered")

	// A source that lost most of its models is broken, not repriced.
	big := map[string]Price{}
	for k, p := range Current().Models {
		big[k] = p
	}
	for i := 0; i < 1000; i++ {
		big[fmt.Sprintf("filler-%d", i)] = Price{Input: 1e-6, Output: 1e-6}
	}
	bigTable := &Table{Models: big, Aliases: map[string]string{}}
	b, err := bigTable.Encode(t1.Add(47 * time.Hour))
	if err != nil || os.WriteFile(l.Path(), b, 0o600) != nil {
		t.Fatal("saving the big table")
	}
	if changed, err := l.Refresh(ctx, t1.Add(48*time.Hour)); changed || err == nil || Version() != bigTable.Version {
		t.Errorf("truncated source: changed=%v err=%v version=%s", changed, err, Version())
	}
	if p, _, ok := Lookup("", "filler-7"); !ok || p.Input != 1e-6 {
		t.Error("truncated source dropped a model")
	}

	// A clock behind the table records nothing (history must only move forward).
	if _, err := l.Refresh(ctx, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("refresh with a clock behind the table: no error")
	}
}

// A new agent version builds the table afresh (its overrides or rules may differ)
// instead of trusting the ETag an older build stored.
func TestLiveRefreshAfterAgentUpdate(t *testing.T) {
	l, src := newLive(t)
	ctx := context.Background()
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := l.Refresh(ctx, t0); err != nil {
		t.Fatal(err)
	}
	l.Builder = "1.0.1"
	if _, err := l.Refresh(ctx, t0.Add(time.Minute)); err != nil || src.count() != 2 || src.lastINM != "" {
		t.Errorf("after update: err=%v requests=%d if-none-match=%q", err, src.count(), src.lastINM)
	}
	if l.Status().Builder != "1.0.1" {
		t.Errorf("status builder %q", l.Status().Builder)
	}
}

// Two processes share a state dir (the daemon and a manual `tally sync`). A change one
// of them recorded keeps its date when the other, still holding the older table in
// memory, refreshes next.
func TestLiveRefreshBuildsOnTheSavedTable(t *testing.T) {
	l, src := newLive(t)
	ctx := context.Background()
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	if _, err := l.Refresh(ctx, day(1)); err != nil {
		t.Fatal(err)
	}
	stale := Current() // what the other process has in memory
	src.set("acme-large", 2, 10)
	if changed, err := l.Refresh(ctx, day(8)); err != nil || !changed {
		t.Fatalf("refresh: changed=%v err=%v", changed, err)
	}
	Use(stale)
	if changed, err := l.Refresh(ctx, day(20)); err != nil || changed {
		t.Fatalf("second process: changed=%v err=%v", changed, err)
	}
	wantCost(t, "acme-large", day(7), 6)   // before the change
	wantCost(t, "acme-large", day(8), 12)  // from the day it was first seen
	wantCost(t, "acme-large", day(19), 12) // not from the second process's refresh
}

// Build must give the same table for the same input every time: a result that depends
// on map order would look like a price change on every refresh.
func TestBuildIsDeterministic(t *testing.T) {
	src := []byte(`{
	  "first/x": {"mode":"chat","litellm_provider":"deepseek","input_cost_per_token":1e-6,"output_cost_per_token":2e-6},
	  "agg-a/x-v3-0324": {"mode":"chat","litellm_provider":"agg-a","input_cost_per_token":7e-6,"output_cost_per_token":8e-6},
	  "agg-b/x-v3-0324": {"mode":"chat","litellm_provider":"agg-b","input_cost_per_token":5e-6,"output_cost_per_token":6e-6},
	  "agg-a/claude-4-sonnet-20250514": {"mode":"chat","litellm_provider":"agg-a","input_cost_per_token":9e-6,"output_cost_per_token":9e-6},
	  "claude-sonnet-4-20250514": {"mode":"chat","litellm_provider":"anthropic","input_cost_per_token":3e-6,"output_cost_per_token":1.5e-5}
	}`)
	first, _, err := Build(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(first)
	for i := 0; i < 50; i++ {
		again, _, err := Build(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(again); string(got) != string(want) {
			t.Fatalf("run %d built a different table", i)
		}
	}
	real, _, err := Build(mustLiteLLMFromTable(t), nil)
	if err != nil || len(real.Models) < 1000 {
		t.Fatalf("building from a full-size source: %d models, err %v", len(real.Models), err)
	}
}

// mustLiteLLMFromTable renders the embedded table's models as a LiteLLM-style source.
func mustLiteLLMFromTable(t *testing.T) []byte {
	t.Helper()
	m := map[string]any{}
	for k, p := range Embedded().Models {
		m[k] = map[string]any{"mode": "chat", "litellm_provider": "openai",
			"input_cost_per_token": p.Input, "output_cost_per_token": p.Output}
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
