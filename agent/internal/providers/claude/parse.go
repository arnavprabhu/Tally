package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

const providerID = "claude"

// maxLineBytes: lines longer than this are skipped (CodexBar skips >512 KiB lines; we are more
// generous because huge tool outputs can push a usage-bearing line past that).
const maxLineBytes = 32 << 20

type jsonlLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	RequestID   string `json:"requestId"`
	RequestID2  string `json:"request_id"`
	SessionID   string `json:"sessionId"`
	SessionID2  string `json:"session_id"`
	Cwd         string `json:"cwd"`
	IsSidechain bool   `json:"isSidechain"`
	Message     *struct {
		ID         string          `json:"id"`
		Model      string          `json:"model"`
		StopReason json.RawMessage `json:"stop_reason"`
		Usage      *struct {
			InputTokens   *int64 `json:"input_tokens"`
			OutputTokens  *int64 `json:"output_tokens"`
			CacheCreation *int64 `json:"cache_creation_input_tokens"`
			CacheRead     *int64 `json:"cache_read_input_tokens"`
			CacheDetail   *struct {
				Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

type row struct {
	ev         core.UsageEvent
	incomplete bool
	cwd        string
}

var (
	markerAssistant = []byte(`"type":"assistant"`)
	markerUsage     = []byte(`"usage"`)
	markerCwd       = []byte(`"cwd":"`)
)

// parseFile parses one Claude Code JSONL transcript into per-response usage events.
// Within the file, repeated chunks of the same response (same message.id + requestId) collapse
// to the final one, matching CodexBar's CostUsageScanner+Claude rules. Events get
// DedupeKey = "<message.id>:<requestId>" (or "session:<sessionId>:<message.id>" when the
// requestId is missing) so the runtime also dedupes across files (sidechains / subagents / resumes).
func parseFile(path string, knownProjects map[string]string) ([]core.UsageEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseReader(f, projectDirName(path), knownProjects)
}

func parseReader(r io.Reader, projDir string, knownProjects map[string]string) ([]core.UsageEvent, error) {
	br := bufio.NewReaderSize(r, 256<<10)
	keyed := map[string]int{} // dedupe key → index in rows
	var rows []row
	fileCwd := ""

	for {
		line, err := readLine(br)
		if len(line) > 0 {
			if fileCwd == "" {
				fileCwd = extractCwd(line)
			}
			if bytes.Contains(line, markerAssistant) && bytes.Contains(line, markerUsage) {
				if rw, key, ok := parseLine(line); ok {
					if key == "" {
						rows = append(rows, rw)
					} else if idx, seen := keyed[key]; seen {
						// Keep the final cumulative chunk; never let an incomplete row replace a complete one.
						if !rw.incomplete || rows[idx].incomplete {
							rows[idx] = rw
						}
					} else {
						keyed[key] = len(rows)
						rows = append(rows, rw)
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return finish(rows, fileCwd, projDir, knownProjects), err
		}
	}
	return finish(rows, fileCwd, projDir, knownProjects), nil
}

func finish(rows []row, fileCwd, projDir string, known map[string]string) []core.UsageEvent {
	fallback := core.ProjectName(fileCwd)
	if fallback == "" {
		fallback = decodeProjectDir(projDir, known)
	}
	out := make([]core.UsageEvent, 0, len(rows))
	for _, rw := range rows {
		if rw.incomplete {
			// Proxy placeholder estimates: excluded from totals (CodexBar marks them "Incomplete").
			continue
		}
		ev := rw.ev
		ev.Project = core.ProjectName(rw.cwd)
		if ev.Project == "" {
			ev.Project = fallback
		}
		out = append(out, ev)
	}
	return out
}

// readLine returns the next line without the trailing newline. Over-long lines are drained
// and returned empty.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	tooLong := false
	for {
		chunk, err := br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(chunk) > maxLineBytes {
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if tooLong {
			return nil, err
		}
		return bytes.TrimRight(buf, "\r\n"), err
	}
}

// extractCwd pulls the "cwd" string value out of a raw JSON line without a full decode.
func extractCwd(line []byte) string {
	i := bytes.Index(line, markerCwd)
	if i < 0 {
		return ""
	}
	start := i + len(markerCwd) - 1 // at the opening quote
	j := start + 1
	for j < len(line) {
		if line[j] == '\\' {
			j += 2
			continue
		}
		if line[j] == '"' {
			break
		}
		j++
	}
	if j >= len(line) {
		return ""
	}
	var s string
	if err := json.Unmarshal(line[start:j+1], &s); err != nil {
		return ""
	}
	return s
}

func parseLine(line []byte) (row, string, bool) {
	var l jsonlLine
	if err := json.Unmarshal(line, &l); err != nil {
		return row{}, "", false
	}
	if l.Type != "assistant" || l.Message == nil || l.Message.Usage == nil {
		return row{}, "", false
	}
	model := strings.TrimSpace(l.Message.Model)
	if model == "" || isSynthetic(model) {
		return row{}, "", false
	}
	ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(l.Timestamp))
	if err != nil {
		return row{}, "", false
	}
	u := l.Message.Usage
	tok := core.Tokens{
		Input:      nonneg(u.InputTokens),
		Output:     nonneg(u.OutputTokens),
		CacheWrite: nonneg(u.CacheCreation),
		CacheRead:  nonneg(u.CacheRead),
	}
	if tok.Total() == 0 {
		return row{}, "", false
	}
	var oneHour int64
	if u.CacheDetail != nil {
		oneHour = min(tok.CacheWrite, max(0, u.CacheDetail.Ephemeral1h))
	}
	// Proxies may log a local, cache-unaware estimate with stop_reason explicitly null.
	incomplete := string(bytes.TrimSpace(l.Message.StopReason)) == "null" &&
		tok.Input > 0 && tok.Output == 0 && u.CacheCreation == nil && u.CacheRead == nil

	norm := NormalizeModel(model)
	reqID := l.RequestID
	if reqID == "" {
		reqID = l.RequestID2
	}
	sessID := l.SessionID
	if sessID == "" {
		sessID = l.SessionID2
	}
	key := ""
	msgID := strings.TrimSpace(l.Message.ID)
	switch {
	case l.Message.ID != "" && reqID != "":
		key = l.Message.ID + ":" + reqID
	case msgID != "" && strings.TrimSpace(sessID) != "":
		key = "session:" + sessID + ":" + l.Message.ID
	}
	ev := core.UsageEvent{
		Provider:  providerID,
		Model:     norm,
		Time:      ts.UTC(),
		Source:    core.SourceLocalLog,
		Tokens:    tok,
		Requests:  1,
		DedupeKey: key,
	}
	if !incomplete {
		ev.CostUSD = cost(norm, ev.Time, tok, oneHour)
	}
	return row{ev: ev, incomplete: incomplete, cwd: l.Cwd}, key, true
}

func nonneg(p *int64) int64 {
	if p == nil || *p < 0 {
		return 0
	}
	return *p
}

func isSynthetic(model string) bool {
	m := strings.ToLower(model)
	return m == "<synthetic>" || m == "synthetic" || strings.HasPrefix(m, "<synthetic")
}

// cost prices the tokens via the shared table, at the rates in effect when they were used.
// pricing.CostAt charges CacheWrite at the 5-minute cache-write rate (1.25× input); CodexBar
// prices 1-hour cache writes at 2× input, so add the 0.75× input premium for the ephemeral_1h
// share.
// priceFn is swappable in tests.
var priceFn = pricing.CostAt

func cost(model string, at time.Time, t core.Tokens, oneHourCacheWrite int64) float64 {
	c := priceFn(providerID, model, at, t)
	if oneHourCacheWrite > 0 {
		const probe = 1_000_000
		inputRate := priceFn(providerID, model, at, core.Tokens{Input: probe}) / probe
		c += float64(oneHourCacheWrite) * inputRate * 0.75
	}
	return c
}

var (
	reBedrockVersion = regexp.MustCompile(`-v\d+:\d+$`)
	reDateSuffix     = regexp.MustCompile(`-\d{8}$`)
)

// NormalizeModel maps raw Claude model ids to stable names (CodexBar normalizeClaudeModel, plus
// dropping the -YYYYMMDD snapshot suffix so dashboards group snapshots together):
// "anthropic.claude-sonnet-4-5-20250929-v1:0" → "claude-sonnet-4-5".
func NormalizeModel(raw string) string {
	m := strings.TrimSpace(raw)
	m = strings.TrimPrefix(m, "anthropic.")
	if strings.Contains(m, "claude-") {
		if i := strings.LastIndex(m, "."); i >= 0 && strings.HasPrefix(m[i+1:], "claude-") {
			m = m[i+1:]
		}
	}
	m = reBedrockVersion.ReplaceAllString(m, "")
	if i := strings.Index(m, "@"); i > 0 && strings.HasPrefix(m, "claude-") { // Vertex: claude-x@20251101
		m = m[:i]
	}
	if strings.HasPrefix(m, "claude-") {
		m = reDateSuffix.ReplaceAllString(m, "")
	}
	return m
}
