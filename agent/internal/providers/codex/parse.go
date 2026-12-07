package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

// Rollout parsing — a pragmatic port of CodexBar's CostUsageScanner (Codex branch).
//
// Codex writes one JSONL "rollout" per session. Usage appears in two shapes:
//
//  1. Ledger rows (newer Codex): {"type":"token_usage_record","payload":{thread_id, turn_id,
//     response_id, usage:{...}}} — one per model response, per-request (not cumulative), with a
//     stable response_id. When present these are authoritative (CodexBar prefers the ledger and
//     treats the matching token_count as a mirror).
//  2. Legacy snapshots: {"type":"event_msg","payload":{"type":"token_count","info":{
//     total_token_usage (cumulative for the thread), last_token_usage (this request)}}}.
//     Per-request deltas are derived from the cumulative counter exactly like CodexBar:
//     repeated snapshots count nothing, the first snapshot counts `last`, later snapshots count
//     `total - previous` when that is <= `last` component-wise (else `last`), stale regressions
//     are skipped and genuine counter resets fall back to `last`. An opening snapshot whose
//     `last` is all zero is inherited context (compact forks) and counts nothing.
//
// Forked / resumed / subagent rollouts copy their ancestors' history (with rewritten
// timestamps) into the new file. Ledger rows are only counted by the thread that owns them
// (payload.thread_id == leaf session id), and legacy snapshots carry a DedupeKey of
// (fork-family root, total vector, last vector) so a copied snapshot collapses onto the
// ancestor's identical one (see CodexBar docs/issue-2037-*: copied rows are field-equal after
// normalisation). The family root is resolved in-file from embedded ancestor session_meta rows
// and again across files in Collect (keys carry the leaf→parent edge for that).
//
// Token mapping (OpenAI semantics → Tally): input_tokens includes cached_input_tokens and
// cache_write_input_tokens; output_tokens includes reasoning_output_tokens. We emit
// Input = input - cached - cacheWrite, CacheRead = cached, CacheWrite = cacheWrite,
// Output = output - reasoning, Reasoning = reasoning — pricing charges Reasoning at the output
// rate, so the cost equals pricing the raw output and nothing is double counted.

const providerID = "codex"

// maxLineBytes guards against pathological lines; usage-bearing lines are small, but
// response_item lines with tool output can be huge (those are skipped without decoding).
const maxLineBytes = 64 << 20

type usageJSON struct {
	Input      int64  `json:"input_tokens"`
	Cached     int64  `json:"cached_input_tokens"`
	CacheRead  int64  `json:"cache_read_input_tokens"`
	CacheWrite int64  `json:"cache_write_input_tokens"`
	Output     int64  `json:"output_tokens"`
	Reasoning  *int64 `json:"reasoning_output_tokens"`
	Total      int64  `json:"total_tokens"`
}

// totals is CodexBar's CostUsageCodexTotals (+ cache writes).
type totals struct {
	In, Cached, Out, Reason, CacheWrite int64
}

func (u *usageJSON) totals() totals {
	t := totals{
		In:         max(0, u.Input),
		Cached:     max(0, max(u.Cached, u.CacheRead)),
		Out:        max(0, u.Output),
		CacheWrite: max(0, u.CacheWrite),
	}
	if u.Reasoning != nil {
		t.Reason = min(max(0, *u.Reasoning), t.Out)
	}
	return t
}

func (t totals) isZero() bool {
	return t.In == 0 && t.Cached == 0 && t.Out == 0 && t.Reason == 0 && t.CacheWrite == 0
}
func (t totals) sum() int64 { return t.In + t.Cached + t.Out + t.Reason }

func (t totals) sub(o totals) totals {
	return totals{max(0, t.In-o.In), max(0, t.Cached-o.Cached), max(0, t.Out-o.Out), max(0, t.Reason-o.Reason), max(0, t.CacheWrite-o.CacheWrite)}
}

func (t totals) atMost(o totals) bool {
	return t.In <= o.In && t.Cached <= o.Cached && t.Out <= o.Out && t.Reason <= o.Reason
}

func (t totals) regressedFrom(prev totals) bool {
	return t.In < prev.In || t.Cached < prev.Cached || t.Out < prev.Out || t.Reason < prev.Reason
}

func (t totals) key() string {
	return fmt.Sprintf("%d,%d,%d,%d,%d", t.In, t.Cached, t.Out, t.Reason, t.CacheWrite)
}

// tokens converts an OpenAI-style per-request usage into Tally's non-overlapping fields.
func (t totals) tokens() core.Tokens {
	cached := min(t.Cached, t.In)
	cw := min(t.CacheWrite, t.In-cached)
	reason := min(t.Reason, t.Out)
	return core.Tokens{
		Input:      t.In - cached - cw,
		CacheRead:  cached,
		CacheWrite: cw,
		Output:     t.Out - reason,
		Reasoning:  reason,
	}
}

// looksLikeStaleRegression mirrors CodexBar's codexLooksLikeStaleRegression (tokscale parity):
// a snapshot slightly below the watermark is an out-of-order replay, not a counter reset.
func looksLikeStaleRegression(cur, prev, last totals) bool {
	if !cur.regressedFrom(prev) {
		return false
	}
	p, c, l := prev.sum(), cur.sum(), last.sum()
	if p <= 0 || c <= 0 || l <= 0 {
		return false
	}
	return c*100 >= p*98 || c+l*2 >= p
}

type rawLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Ordinal   *int64          `json:"ordinal"`
	Payload   json.RawMessage `json:"payload"`
}

type payloadJSON struct {
	Type string `json:"type"`

	// session_meta
	ID                   string          `json:"id"`
	ForkedFromID         string          `json:"forked_from_id"`
	ForkedFromIDCamel    string          `json:"forkedFromId"`
	ParentSessionID      string          `json:"parent_session_id"`
	ParentSessionIDCamel string          `json:"parentSessionId"`
	Cwd                  string          `json:"cwd"`
	CreatorAccountID     string          `json:"creator_account_id"`
	SubagentStartOrdinal *int64          `json:"subagent_history_start_ordinal"`
	Source               json.RawMessage `json:"source"`

	// turn_context
	Model  string `json:"model"`
	TurnID string `json:"turn_id"`

	// event_msg/token_count
	Info *struct {
		Total *usageJSON `json:"total_token_usage"`
		Last  *usageJSON `json:"last_token_usage"`
	} `json:"info"`
	RateLimits json.RawMessage `json:"rate_limits"`

	// token_usage_record
	ThreadID   string     `json:"thread_id"`
	ResponseID string     `json:"response_id"`
	Usage      *usageJSON `json:"usage"`

	// event_msg/thread_settings_applied
	ThreadSettings *struct {
		Model string `json:"model"`
		Cwd   string `json:"cwd"`
	} `json:"thread_settings"`
}

func (p *payloadJSON) parentID() string {
	for _, s := range []string{p.ForkedFromID, p.ForkedFromIDCamel, p.ParentSessionID, p.ParentSessionIDCamel} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

var (
	mSessionMeta = []byte(`"session_meta"`)
	mTurnContext = []byte(`"turn_context"`)
	mTokenCount  = []byte(`"token_count"`)
	mLedger      = []byte(`"token_usage_record"`)
	mSettings    = []byte(`"thread_settings_applied"`)
)

func interesting(line []byte) bool {
	return bytes.Contains(line, mTokenCount) || bytes.Contains(line, mLedger) ||
		bytes.Contains(line, mTurnContext) || bytes.Contains(line, mSessionMeta) ||
		bytes.Contains(line, mSettings)
}

// Dedupe key layout for legacy snapshots: "codex:tc:<root>\x1f<leaf>\x1f<parent>\x1f<vectors>".
// Collect rewrites it to "codex:tc:<resolved root>\x1f<vectors>" once all files are known.
const (
	keyTC     = "codex:tc:"
	keyLedger = "codex:resp:"
	keySep    = "\x1f"
)

// parseRolloutFile parses one rollout file into per-request usage events.
func parseRolloutFile(path string) ([]core.UsageEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseRollout(f)
}

type metaInfo struct {
	id, parent string
}

func parseRollout(r io.Reader) ([]core.UsageEvent, error) {
	br := bufio.NewReaderSize(r, 256<<10)

	var (
		leafID, leafParent, accountID string
		metas                         []metaInfo
		subagentStart                 *int64
		cwd, model                    string
		turnModels                    = map[string]string{}
		sawLedger                     bool

		prevTotal  *totals // baseline (raw cumulative counter)
		seenTotals = map[string]bool{}

		legacy        []core.UsageEvent // legacy events; keys finalised at the end
		ledger        []core.UsageEvent
		lastLeg       = -1 // index into legacy of the most recent emitted legacy event
		lastLegTotals totals
	)

	emit := func(dst *[]core.UsageEvent, ts time.Time, mdl string, t totals, key string) {
		tok := t.tokens()
		if tok.Total() == 0 {
			return
		}
		if mdl == "" {
			mdl = "unknown"
		}
		*dst = append(*dst, core.UsageEvent{
			Provider:  providerID,
			Model:     mdl,
			Project:   core.ProjectName(cwd),
			Time:      ts,
			Source:    core.SourceLocalLog,
			Tokens:    tok,
			Requests:  1,
			CostUSD:   pricing.CostAt(providerID, mdl, ts, tok),
			DedupeKey: key,
		})
	}

	for {
		line, err := readLine(br)
		if len(line) > 0 && interesting(line) {
			var rl rawLine
			if json.Unmarshal(line, &rl) == nil && len(rl.Payload) > 0 && rl.Payload[0] == '{' {
				handleLine := true
				var p payloadJSON
				if json.Unmarshal(rl.Payload, &p) != nil {
					handleLine = false
				}
				ts := parseTime(rl.Timestamp)
				if handleLine {
					switch rl.Type {
					case "session_meta":
						id := strings.TrimSpace(p.ID)
						metas = append(metas, metaInfo{id: id, parent: p.parentID()})
						if len(metas) == 1 { // first meta is the authoritative leaf
							leafID, leafParent = id, p.parentID()
							accountID = strings.TrimSpace(p.CreatorAccountID)
							subagentStart = p.SubagentStartOrdinal
							if p.Cwd != "" {
								cwd = p.Cwd
							}
						}
					case "turn_context":
						if m := strings.TrimSpace(p.Model); m != "" {
							model = m
							if p.TurnID != "" {
								turnModels[p.TurnID] = m
							}
						}
						if p.Cwd != "" {
							cwd = p.Cwd
						}
					case "token_usage_record":
						if !sawLedger {
							sawLedger = true
							// A token_count mirror written just before its ledger row must not count twice.
							if lastLeg >= 0 && lastLeg == len(legacy)-1 && p.Usage != nil && lastLegTotals == p.Usage.totals() {
								legacy = legacy[:lastLeg]
							}
						}
						if p.Usage == nil || strings.TrimSpace(p.ResponseID) == "" || ts.IsZero() {
							break
						}
						if leafID != "" && p.ThreadID != "" && p.ThreadID != leafID {
							break // copied ancestor row; the owning thread's file bills it
						}
						mdl := turnModels[p.TurnID]
						if mdl == "" {
							mdl = model
						}
						emit(&ledger, ts, mdl, p.Usage.totals(), keyLedger+strings.TrimSpace(p.ResponseID))
					case "event_msg":
						switch p.Type {
						case "thread_settings_applied":
							if p.ThreadSettings != nil {
								if model == "" && p.ThreadSettings.Model != "" {
									model = strings.TrimSpace(p.ThreadSettings.Model)
								}
								if p.ThreadSettings.Cwd != "" {
									cwd = p.ThreadSettings.Cwd
								}
							}
						case "token_count":
							if p.Info == nil || ts.IsZero() {
								break
							}
							var total, last *totals
							if p.Info.Total != nil {
								t := p.Info.Total.totals()
								total = &t
							}
							if p.Info.Last != nil {
								t := p.Info.Last.totals()
								last = &t
							}
							inherited := subagentStart != nil && rl.Ordinal != nil && *rl.Ordinal < *subagentStart
							delta, ok := legacyDelta(&prevTotal, seenTotals, total, last)
							if !ok || inherited || sawLedger {
								break
							}
							vec := ""
							if total != nil {
								vec += total.key()
							}
							vec += "|"
							if last != nil {
								vec += last.key()
							}
							key := keyTC + keySep + leafID + keySep + leafParent + keySep + vec
							before := len(legacy)
							emit(&legacy, ts, model, delta, key)
							if len(legacy) > before {
								lastLeg = len(legacy) - 1
								if last != nil {
									lastLegTotals = *last
								} else {
									lastLegTotals = delta
								}
							}
						}
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
	}

	// In-file family root: follow forked_from_id through embedded ancestor metas. A leaf with
	// embedded ancestors but no explicit parent (subagents) adopts the first embedded ancestor.
	root := familyRoot(leafID, leafParent, metas)
	acctKey := core.AccountKey(accountID)
	out := make([]core.UsageEvent, 0, len(ledger)+len(legacy))
	for _, e := range ledger {
		e.AccountKey = acctKey
		out = append(out, e)
	}
	for _, e := range legacy {
		e.AccountKey = acctKey
		// keyTC + sep + leaf + sep + parent + sep + vec  →  keyTC + root + sep + leaf + sep + parent + sep + vec
		e.DedupeKey = keyTC + root + strings.TrimPrefix(e.DedupeKey, keyTC)
		out = append(out, e)
	}
	return out, nil
}

// legacyDelta advances the cumulative-counter state for one token_count snapshot and returns
// the per-request usage to count (ok=false: nothing to count).
func legacyDelta(prev **totals, seen map[string]bool, total, last *totals) (totals, bool) {
	if total == nil {
		if last == nil {
			return totals{}, false
		}
		// No cumulative counter: count `last` and advance a synthetic baseline.
		base := totals{}
		if *prev != nil {
			base = **prev
		}
		nb := totals{base.In + last.In, base.Cached + last.Cached, base.Out + last.Out, base.Reason + last.Reason, base.CacheWrite + last.CacheWrite}
		*prev = &nb
		return *last, true
	}
	k := total.key()
	if seen[k] {
		return totals{}, false // repeated snapshot (or copied replay of one)
	}
	if *prev == nil {
		seen[k] = true
		t := *total
		*prev = &t
		if last == nil {
			return *total, true
		}
		if last.isZero() {
			return totals{}, false // inherited opening snapshot (compact fork / resume)
		}
		return *last, true
	}
	p := **prev
	l := totals{}
	if last != nil {
		l = *last
	}
	if total.regressedFrom(p) {
		if looksLikeStaleRegression(*total, p, l) {
			return totals{}, false // out-of-order replay; keep the watermark
		}
		// Genuine counter reset (new thread counter): count this request and rebase.
		seen[k] = true
		t := *total
		*prev = &t
		if last == nil {
			return *total, true
		}
		return l, true
	}
	seen[k] = true
	t := *total
	*prev = &t
	d := total.sub(p)
	if last == nil || d.atMost(l) {
		return d, true
	}
	return l, true
}

func familyRoot(leaf, parent string, metas []metaInfo) string {
	if leaf == "" {
		return ""
	}
	parents := map[string]string{}
	for _, m := range metas {
		if m.id != "" && m.parent != "" && m.parent != m.id {
			if _, ok := parents[m.id]; !ok {
				parents[m.id] = m.parent
			}
		}
	}
	if parent == "" {
		for _, m := range metas[1:] {
			if m.id != "" && m.id != leaf {
				parents[leaf] = m.id
				break
			}
		}
	}
	return resolveRoot(leaf, parents)
}

func resolveRoot(id string, parents map[string]string) string {
	seen := map[string]bool{}
	for {
		p, ok := parents[id]
		if !ok || p == "" || seen[p] {
			return id
		}
		seen[id] = true
		id = p
	}
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02T15:04:05.999999999", s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

// readLine returns the next line (without the newline). Lines longer than maxLineBytes are
// consumed and returned empty.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	tooLong := false
	for {
		chunk, err := br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(chunk) > maxLineBytes {
				tooLong, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if tooLong {
			return nil, err
		}
		return bytes.TrimRight(buf, "\r\n"), err
	}
}
