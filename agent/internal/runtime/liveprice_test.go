package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/config"
	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

var (
	liveMu     sync.Mutex
	liveEvents []core.UsageEvent
)

func init() {
	core.Register(&fakeProv{id: "zzlive", kinds: []core.Kind{core.KindLocalLogs}, on: true,
		detect: func(*core.Env) bool { liveMu.Lock(); defer liveMu.Unlock(); return liveEvents != nil },
		collect: func(context.Context, *core.Env) (*core.Result, error) {
			liveMu.Lock()
			defer liveMu.Unlock()
			return &core.Result{Events: append([]core.UsageEvent(nil), liveEvents...)}, nil
		}})
}

// A sync refreshes prices before it collects, and a live price change only reaches
// usage from that sync on: hours recorded earlier cost the same when re-read later.
func TestSyncPricesWithLiveTable(t *testing.T) {
	var (
		srcMu  sync.Mutex
		usdIn  = 1.0 // per million input tokens
		broken bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srcMu.Lock()
		defer srcMu.Unlock()
		if broken {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"zzlive-model":{"mode":"chat","litellm_provider":"zz","input_cost_per_token":%g,"output_cost_per_token":%g}}`, usdIn/1e6, usdIn/1e6)
	}))
	defer srv.Close()
	setPrice := func(v float64) { srcMu.Lock(); usdIn = v; srcMu.Unlock() }

	pricing.Use(&pricing.Table{Version: "seed", Generated: "2026-01-01T00:00:00Z",
		Models: map[string]pricing.Price{"zzlive-model": {Input: 1e-6, Output: 1e-6}}, Aliases: map[string]string{}})
	t.Cleanup(func() { pricing.UseLiveFile("") })

	cfg, _ := config.LoadFrom(filepath.Join(t.TempDir(), "config.json"))
	cfg.DeviceID = "dev1"
	st, _ := state.New(t.TempDir())
	now := fakeNow
	rt := &Runtime{Cfg: cfg, Store: st, Version: "0.1.0", Server: "http://127.0.0.1:1", Now: func() time.Time { return now },
		Prices: &pricing.Live{Dir: st.Dir, Builder: "0.1.0", URL: srv.URL}}

	use := func(at time.Time) core.UsageEvent {
		return core.UsageEvent{Model: "zzlive-model", Time: at, Tokens: core.Tokens{Input: 1_000_000}, Requests: 1}
	}
	setEvents := func(evs ...core.UsageEvent) { liveMu.Lock(); liveEvents = evs; liveMu.Unlock() }
	t.Cleanup(func() { liveMu.Lock(); liveEvents = nil; liveMu.Unlock() })

	// costs re-reads everything from scratch (a dry run keeps no ledger) and returns
	// the cost of each hour.
	costs := func() map[string]float64 {
		t.Helper()
		res, err := rt.Sync(context.Background(), SyncOptions{DryRun: true, Providers: []string{"zzlive"}})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for _, r := range res.Payload.Usage {
			h, err := time.Parse(time.RFC3339, r.Hour)
			if err != nil {
				t.Fatalf("hour %q: %v", r.Hour, err)
			}
			out[h.UTC().Format("15h")] = r.CostUSD
		}
		return out
	}
	expect := func(when string, got map[string]float64, want map[string]float64) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: hours %v, want %v", when, got, want)
		}
		for h, w := range want {
			if g := got[h]; g < w-1e-9 || g > w+1e-9 {
				t.Errorf("%s: hour %s cost $%g, want $%g", when, h, g, w)
			}
		}
	}

	// 16:30. $1 per million.
	e1 := use(fakeNow.Add(-2 * time.Hour)) // 14:30
	setEvents(e1)
	expect("first sync", costs(), map[string]float64{"14h": 1})

	// The price triples. The next sync, at 18:30, is the first to see it.
	setPrice(3)
	now = fakeNow.Add(2 * time.Hour)
	e2 := use(fakeNow.Add(time.Hour)) // 17:30, before this machine saw the change
	e3 := use(now)                    // 18:30
	setEvents(e1, e2, e3)
	expect("after the change", costs(), map[string]float64{"14h": 1, "17h": 1, "18h": 3})
	if pricing.Version() == "seed" {
		t.Error("the refreshed table is not the active one")
	}

	// Source down at 20:30: the sync still works and every hour keeps its cost.
	srcMu.Lock()
	broken = true
	srcMu.Unlock()
	now = fakeNow.Add(4 * time.Hour)
	setEvents(e1, e2, e3, use(now))
	expect("source down", costs(), map[string]float64{"14h": 1, "17h": 1, "18h": 3, "20h": 3})
}
