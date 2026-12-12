package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/state"
)

// Files Live keeps in the state dir.
const (
	LiveFile     = "pricing-live.json"      // this machine's table, in the pricing.json format
	liveMetaFile = "pricing-live-meta.json" // LiveStatus
)

// Defaults for Live.
const (
	DefaultLiveEvery = time.Hour
	liveRetryAfter   = 15 * time.Minute // after a failed check
	liveMaxBody      = 64 << 20
	liveTimeout      = 60 * time.Second
)

// Live keeps this machine's price table current between releases. The table built
// into the binary is only as fresh as the release; Live re-reads the source the
// generator uses (LiteLLM's price list, every model at once), builds the table with
// the same code (Build) and makes it the active one.
//
// It gives live prices the guarantee the embedded history gives released ones. The
// new table succeeds the active one through Supersede, dated at the refresh: whatever
// changed keeps its old value for usage before that moment, so a price change applies
// from when this machine first saw it and never to usage it has already priced. The
// result is saved in the state dir (LiveFile) and is the active table from then on,
// across restarts and agent updates; the embedded table is the seed the first refresh
// starts from, and stays the active table for as long as the source agrees with it.
type Live struct {
	Dir       string        // state dir
	Builder   string        // agent version: a new agent builds the table afresh
	URL       string        // source table ("" = LiteLLMURL)
	HTTP      *http.Client  // nil = a client with a 60s timeout
	UserAgent string        // sent when set
	Every     time.Duration // minimum time between checks (0 = DefaultLiveEvery)
}

// LiveStatus is what Live remembers between runs.
type LiveStatus struct {
	CheckedAt time.Time `json:"checked_at,omitzero"` // last attempt
	OKAt      time.Time `json:"ok_at,omitzero"`      // last attempt that reached the source
	ChangedAt time.Time `json:"changed_at,omitzero"` // last time a refresh changed a price
	ETag      string    `json:"etag,omitempty"`      // of the source last folded in
	Source    string    `json:"source,omitempty"`    // URL it came from
	Table     string    `json:"table,omitempty"`     // version of the table it was folded into
	Builder   string    `json:"builder,omitempty"`
	Error     string    `json:"error,omitempty"` // why the last attempt failed
}

// Path is the live table's file.
func (l *Live) Path() string { return filepath.Join(l.Dir, LiveFile) }

// Status reads what the last refresh recorded (zero when there was none).
func (l *Live) Status() LiveStatus {
	var s LiveStatus
	if b, err := os.ReadFile(filepath.Join(l.Dir, liveMetaFile)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func (l *Live) saveStatus(s LiveStatus) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return state.WriteFileAtomic(filepath.Join(l.Dir, liveMetaFile), b)
}

// Refresh checks the source when the last check is old enough and reports whether
// any price changed. On any failure the active table simply stays as it is: an
// unreachable or broken source can't change what usage costs.
func (l *Live) Refresh(ctx context.Context, now time.Time) (changed bool, err error) {
	now = now.UTC().Truncate(time.Second)
	// The saved table is the one to succeed: another process (a manual `tally sync`
	// next to the daemon) may have refreshed it since this one loaded its copy, and
	// building on a stale copy would re-date the changes that process recorded.
	if t := readTable(l.Path()); t != nil && t.Version != Current().Version {
		Use(t)
	}
	prev := Current()
	st := l.Status()
	url := l.URL
	if url == "" {
		url = LiteLLMURL
	}
	// The saved ETag only says "nothing new" for the source, table and builder it was
	// folded into; a different source, a different active table or a new agent starts
	// over.
	inSync := st.Table == prev.Version && st.Builder == l.Builder && st.Source == url
	wait := l.Every
	if wait <= 0 {
		wait = DefaultLiveEvery
	}
	if st.Error != "" && wait > liveRetryAfter {
		wait = liveRetryAfter
	}
	if inSync && !now.Before(st.CheckedAt) && now.Sub(st.CheckedAt) < wait {
		return false, nil
	}
	// History boundaries must only move forward: with a clock behind the table, a
	// change recorded now would be dated before changes already on record.
	if g, perr := time.Parse(time.RFC3339, prev.Generated); perr == nil && now.Before(g) {
		return false, fmt.Errorf("clock (%s) is behind the price table (%s): not refreshing",
			now.Format(time.RFC3339), prev.Generated)
	}

	fail := func(e error) (bool, error) {
		st.CheckedAt, st.Error = now, e.Error()
		_ = l.saveStatus(st)
		return false, e
	}
	body, etag, notModified, err := l.fetch(ctx, url, st.ETag, inSync)
	if err != nil {
		return fail(err)
	}
	if notModified {
		st.CheckedAt, st.OKAt, st.Error = now, now, ""
		return false, l.saveStatus(st)
	}
	next, _, err := Build(body, nil)
	if err != nil {
		return fail(err)
	}
	// A source that suddenly lacks a large part of the table is broken, not repriced.
	if len(next.Models)*5 < len(prev.Models)*4 {
		return fail(fmt.Errorf("source has %d models, the current table %d: keeping the current prices",
			len(next.Models), len(prev.Models)))
	}
	// A model the source no longer lists keeps its last price: a list that prunes an
	// old model must not turn usage of it into $0. (Only a release drops models.)
	for k, p := range prev.Models {
		if _, ok := next.Models[k]; !ok {
			next.Models[k] = p
		}
	}
	for k, target := range prev.Aliases {
		if _, ok := next.Aliases[k]; !ok {
			if _, ok := next.Models[target]; ok {
				next.Aliases[k] = target
			}
		}
	}
	Supersede(prev, next, now)
	// Nothing superseded and nothing added: the same prices; keep the table as it is.
	changed = next.History.Len() != prev.History.Len() ||
		len(next.Models) != len(prev.Models) || len(next.Aliases) != len(prev.Aliases)
	if changed {
		b, err := next.Encode(now)
		if err != nil {
			return fail(err)
		}
		if err := state.WriteFileAtomic(l.Path(), b); err != nil {
			return fail(err)
		}
		Use(next)
		st.ChangedAt, st.Table = now, next.Version
	} else {
		st.Table = prev.Version
	}
	st.CheckedAt, st.OKAt, st.ETag, st.Source, st.Builder, st.Error = now, now, etag, url, l.Builder, ""
	return changed, l.saveStatus(st)
}

func (l *Live) fetch(ctx context.Context, url, etag string, conditional bool) (body []byte, newETag string, notModified bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, liveTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", false, err
	}
	if conditional && etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if l.UserAgent != "" {
		req.Header.Set("User-Agent", l.UserAgent)
	}
	client := l.HTTP
	if client == nil {
		client = &http.Client{Timeout: liveTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", false, fmt.Errorf("fetching prices: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, etag, true, nil
	case resp.StatusCode != http.StatusOK:
		return nil, "", false, fmt.Errorf("fetching prices: HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, liveMaxBody+1))
	if err != nil {
		return nil, "", false, fmt.Errorf("fetching prices: %w", err)
	}
	if len(body) > liveMaxBody {
		return nil, "", false, errors.New("fetching prices: response too large")
	}
	return body, resp.Header.Get("ETag"), false, nil
}
