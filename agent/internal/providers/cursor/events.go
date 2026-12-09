package cursor

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const (
	eventsPageSize = 1000
	eventsMaxPages = 40
	// maxEventsWindow bounds how far back we page through account events per run.
	maxEventsWindow = 35 * 24 * time.Hour
)

// usageEvent is one row of get-filtered-usage-events.usageEventsDisplay.
type usageEvent struct {
	TimestampMS int64
	Model       string
	Tokens      core.Tokens
	CostCents   *float64 // tokenUsage.totalCents when reported
	raw         string   // canonical form for boundary-overlap detection
}

// parseEventsPage decodes one page. Returns events and the reported total count (-1 if absent).
func parseEventsPage(data []byte) ([]usageEvent, int, error) {
	root, err := idekit.DecodeJSONObject(data)
	if err != nil {
		return nil, 0, err
	}
	total := -1
	if n, ok := idekit.Num(root["totalUsageEventsCount"]); ok {
		total = int(n)
	}
	if len(root) == 0 {
		return nil, 0, nil
	}
	rows := idekit.Arr(root["usageEventsDisplay"])
	if rows == nil && root["usageEventsDisplay"] != nil {
		return nil, total, fmt.Errorf("usageEventsDisplay is not an array")
	}
	out := make([]usageEvent, 0, len(rows))
	for _, r := range rows {
		m := idekit.Obj(r)
		if m == nil {
			continue
		}
		ts, _ := idekit.Num(m["timestamp"])
		ev := usageEvent{TimestampMS: int64(ts), Model: idekit.Str(m["model"])}
		if ev.Model == "" {
			ev.Model = "unknown"
		}
		if tu := idekit.Obj(m["tokenUsage"]); tu != nil {
			ev.Tokens = core.Tokens{
				Input:      int64(idekit.NumOr(tu["inputTokens"], 0)),
				Output:     int64(idekit.NumOr(tu["outputTokens"], 0)),
				CacheWrite: int64(idekit.NumOr(tu["cacheWriteTokens"], 0)),
				CacheRead:  int64(idekit.NumOr(tu["cacheReadTokens"], 0)),
			}
			if c, ok := idekit.Num(tu["totalCents"]); ok && c >= 0 {
				ev.CostCents = &c
			}
		}
		b, _ := json.Marshal(m)
		ev.raw = string(b)
		out = append(out, ev)
	}
	return out, total, nil
}

// dropBoundaryOverlap removes rows repeated across adjacent page boundaries,
// at most `excess` rows in total (the API has no stable event id).
func dropBoundaryOverlap(pages [][]usageEvent, excess int) []usageEvent {
	if len(pages) == 0 {
		return nil
	}
	out := append([]usageEvent(nil), pages[0]...)
	for i := 1; i < len(pages); i++ {
		prev, cur := pages[i-1], pages[i]
		overlap := 0
		for k := min(len(prev), len(cur)); k > 0; k-- {
			match := true
			for j := 0; j < k; j++ {
				if prev[len(prev)-k+j].raw != cur[j].raw {
					match = false
					break
				}
			}
			if match {
				overlap = k
				break
			}
		}
		if overlap > excess {
			overlap = excess
		}
		excess -= overlap
		out = append(out, cur[overlap:]...)
	}
	return out
}

// lastFetched remembers (per account, in-process) when events were last fetched so a
// long-running daemon only re-pages the recent hours; Replace semantics make the
// overlapping hours idempotent.
var (
	lastMu      sync.Mutex
	lastFetched = map[string]time.Time{}
)

func fetchEvents(ctx context.Context, env *core.Env, s session, acct string) ([]core.UsageEvent, error) {
	now := idekit.Now(env)
	since := now.Add(-maxEventsWindow)
	if !env.Since.IsZero() && env.Since.After(since) {
		since = env.Since
	}
	lastMu.Lock()
	if lf, ok := lastFetched[acct]; ok && lf.Add(-2*time.Hour).After(since) {
		since = lf.Add(-2 * time.Hour)
	}
	lastMu.Unlock()
	since = since.Truncate(time.Hour)
	var pages [][]usageEvent
	total := -1
	got := 0
	for page := 1; page <= eventsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body := map[string]any{
			"page": page, "pageSize": eventsPageSize,
			"startDate": strconv.FormatInt(since.UnixMilli(), 10),
			"endDate":   strconv.FormatInt(now.UnixMilli(), 10),
		}
		req := idekit.Request{
			Method: "POST",
			URL:    baseURL + "/api/dashboard/get-filtered-usage-events",
			Header: map[string]string{"Cookie": s.cookie, "Origin": baseURL, "Accept": "application/json"},
			Body:   body,
		}
		if s.bearer != "" {
			req = rpcRequest(s.bearer, "GetFilteredUsageEvents", body)
		}
		resp, err := idekit.DoOK(ctx, env, req)
		if err != nil {
			return nil, err
		}
		evs, t, err := parseEventsPage(resp.Body)
		if err != nil {
			return nil, err
		}
		if t >= 0 {
			total = t
		}
		if len(evs) == 0 {
			break
		}
		pages = append(pages, evs)
		got += len(evs)
		if len(evs) < eventsPageSize {
			break
		}
		if page == eventsMaxPages {
			return nil, fmt.Errorf("more than %d usage events; refusing a partial total", eventsMaxPages*eventsPageSize)
		}
	}
	excess := 0
	if total >= 0 && got > total {
		excess = got - total
	}
	lastMu.Lock()
	lastFetched[acct] = now
	lastMu.Unlock()
	return aggregate(dropBoundaryOverlap(pages, excess), acct, since), nil
}

// aggregate folds events into absolute (hour, model) totals.
func aggregate(evs []usageEvent, acct string, since time.Time) []core.UsageEvent {
	type key struct {
		hour  int64
		model string
	}
	agg := map[key]*core.UsageEvent{}
	for _, e := range evs {
		if e.TimestampMS <= 0 {
			continue
		}
		t := time.UnixMilli(e.TimestampMS).UTC()
		if t.Before(since) {
			continue
		}
		k := key{t.Truncate(time.Hour).Unix(), e.Model}
		u := agg[k]
		if u == nil {
			u = &core.UsageEvent{Provider: id, AccountKey: acct, Model: e.Model,
				Time: t.Truncate(time.Hour), Source: core.SourceProviderAPI}
			agg[k] = u
		}
		u.Tokens.Add(e.Tokens)
		u.Requests++
		if e.CostCents != nil {
			u.CostUSD += *e.CostCents / 100
		} else {
			u.CostUSD += pricing.CostAt(id, e.Model, t, e.Tokens)
		}
	}
	out := make([]core.UsageEvent, 0, len(agg))
	for _, u := range agg {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].Model < out[j].Model
	})
	return out
}
