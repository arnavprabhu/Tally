// Package antigravity reports Google Antigravity model quota (Gemini / Claude+GPT
// five-hour and weekly groups) by talking to the local language server that the
// Antigravity app or IDE extension runs on 127.0.0.1 — the same local endpoints
// the app's own UI uses (RetrieveUserQuotaSummary, GetUserStatus) — and falling
// back to `agy -p /usage --output-format json` when the local server is absent or
// requires an unexposed CSRF token (agy >= 1.2.2). No OAuth tokens are read or
// refreshed.
// Port of CodexBar Providers/Antigravity (local probe + CLI print usage).
package antigravity

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "antigravity"

const (
	pathQuotaSummary = "/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary"
	pathUserStatus   = "/exa.language_server_pb.LanguageServerService/GetUserStatus"
)

var (
	listProcesses = func(ctx context.Context) (string, error) {
		return idekit.RunCommand(ctx, 3*time.Second, "/bin/ps", []string{"-ax", "-o", "pid=,command="})
	}
	listPorts = func(ctx context.Context, pid int) (string, error) {
		bin := "/usr/sbin/lsof"
		if !idekit.Exists(bin) {
			bin = "lsof"
		}
		return idekit.RunCommand(ctx, 3*time.Second, bin, []string{"-nP", "-iTCP", "-sTCP:LISTEN", "-a", "-p", strconv.Itoa(pid)})
	}
	// localClient talks to 127.0.0.1 only; the language server uses a self-signed cert.
	// The loopback port is trusted-by-discovery: it comes from lsof of the real
	// language-server process (found via ps), never from config. Because TLS is not
	// verified, redirects are never followed — a 3xx must not carry the CSRF token
	// anywhere else.
	localClient = &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // loopback only
			Proxy:           nil,
		},
	}
	findCLI = func(env *core.Env) string {
		return idekit.FindBinary(idekit.Home(env), "agy", "AGY_CLI_PATH")
	}
	runCLI = runAgyUsage
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Antigravity",
			Kinds:       []core.Kind{core.KindLocalLogs, core.KindLocalAuth},
			DefaultOn:   true,
			Description: "Antigravity token usage from conversation DBs + model quota groups",
			Docs:        "Reads antigravity*/conversations/*.db under ~/.gemini and T3 Code's ~/.t3/userdata/providers/antigravity/* for token usage; quota from the local Antigravity language server or `agy -p /usage` (`AGY_CLI_PATH` overrides)",
			// 1: also reads antigravity-acp/ and T3 Code's private gemini dirs.
			Rescan: 1,
		},
		DetectFn: func(env *core.Env) bool {
			h := idekit.Home(env)
			if idekit.AnyExists("/Applications/Antigravity.app", filepath.Join(h, "Applications", "Antigravity.app")) || findCLI(env) != "" {
				return true
			}
			for _, root := range conversationDBRoots(h) {
				if idekit.Exists(root) {
					return true
				}
			}
			return false
		},
		CollectFn: collect,
	})
}

type server struct {
	pid     int
	csrf    string
	extPort int
	extCSRF string
	cli     bool
}

var (
	pidRE  = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)
	portRE = regexp.MustCompile(`:(\d+)\s+\(LISTEN\)`)
)

func flag(cmd, name string) string {
	re := regexp.MustCompile(regexp.QuoteMeta(name) + `(?:=|\s+)(\S+)`)
	if m := re.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return ""
}

// parseProcesses finds Antigravity language servers in `ps -ax -o pid=,command=` output.
func parseProcesses(out string) []server {
	var res []server
	for _, line := range strings.Split(out, "\n") {
		m := pidRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		cmd := m[2]
		lower := strings.ToLower(cmd)
		exe := strings.Fields(lower)
		if len(exe) == 0 {
			continue
		}
		base := filepath.Base(exe[0])
		isLS := strings.HasPrefix(base, "language_server") || strings.HasPrefix(base, "language-server")
		isCLI := strings.Contains(lower, "antigravity-cli") || strings.Contains(lower, "antigravity_cli") || base == "agy"
		marker := strings.Contains(lower, "--app_data_dir") && strings.Contains(lower, "antigravity") ||
			strings.Contains(lower, "antigravity.app") || strings.Contains(lower, "/antigravity/")
		if !(isLS && marker) && !isCLI {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		s := server{pid: pid, csrf: flag(cmd, "--csrf_token"), extCSRF: flag(cmd, "--extension_server_csrf_token"), cli: isCLI && !isLS}
		s.extPort, _ = strconv.Atoi(flag(cmd, "--extension_server_port"))
		if s.csrf == "" && !s.cli {
			continue // desktop/IDE servers require a CSRF token
		}
		res = append(res, s)
	}
	return res
}

func parsePorts(out string) []int {
	seen := map[int]bool{}
	var ports []int
	for _, m := range portRE.FindAllStringSubmatch(out, -1) {
		p, _ := strconv.Atoi(m[1])
		if p > 0 && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	sort.Ints(ports)
	return ports
}

type endpoint struct {
	url  string
	csrf string
}

func post(ctx context.Context, ep endpoint, path string, body any) ([]byte, error) {
	buf, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", ep.url+path, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if ep.csrf != "" {
		req.Header.Set("X-Codeium-Csrf-Token", ep.csrf)
	}
	resp, err := localClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return data, nil
}

var defaultBody = map[string]any{"metadata": map[string]any{"ideName": "antigravity", "extensionName": "antigravity", "ideVersion": "unknown", "locale": "en"}}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	events := collectLogs(ctx, env)
	res, err := collectQuota(ctx, env)
	if err != nil {
		if len(events) > 0 {
			return &core.Result{Events: events}, err
		}
		return nil, err
	}
	res.Events = events
	return res, nil
}

func collectQuota(ctx context.Context, env *core.Env) (*core.Result, error) {
	var servers []server
	var psErr error
	if out, err := listProcesses(ctx); err != nil {
		psErr = err
	} else {
		servers = parseProcesses(out)
	}
	// Prefer desktop/IDE language servers that expose a CSRF token over tokenless
	// `agy` CLI processes (agy >= 1.2.2 rejects tokenless local requests with 401).
	sort.SliceStable(servers, func(i, j int) bool {
		return (servers[i].csrf != "") && (servers[j].csrf == "")
	})

	var lastErr error
	for _, s := range servers {
		var eps []endpoint
		if po, err := listPorts(ctx, s.pid); err == nil {
			for _, p := range parsePorts(po) {
				eps = append(eps, endpoint{url: "https://127.0.0.1:" + strconv.Itoa(p), csrf: s.csrf})
			}
		}
		if s.extPort > 0 {
			c := s.extCSRF
			if c == "" {
				c = s.csrf
			}
			eps = append(eps, endpoint{url: "http://127.0.0.1:" + strconv.Itoa(s.extPort), csrf: c})
		}
		for _, ep := range eps {
			res, err := fetch(ctx, ep)
			if err == nil {
				return res, nil
			}
			// Keep an HTTP status error (e.g. HTTP 401) rather than letting a
			// subsequent non-TLS port's transport error mask it.
			if lastErr == nil || !strings.Contains(lastErr.Error(), "HTTP ") {
				lastErr = err
			}
		}
	}

	if bin := findCLI(env); bin != "" {
		out, err := runCLI(ctx, bin)
		if res, parseErr := parseCLIUsageReport(out); parseErr == nil {
			return res, nil
		} else if err != nil {
			return nil, idekit.Errf(id, "%v", err)
		} else {
			return nil, idekit.Errf(id, "%v", parseErr)
		}
	}

	if psErr != nil {
		return nil, idekit.Errf(id, "ps: %v", psErr)
	}
	if len(servers) == 0 {
		return nil, idekit.Errf(id, "Antigravity app / agy is not running (quota is read from its local server)")
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no listening port found")
	}
	return nil, idekit.Errf(id, "local server unreachable: %v", lastErr)
}

func fetch(ctx context.Context, ep endpoint) (*core.Result, error) {
	var status map[string]any
	statusData, statusErr := post(ctx, ep, pathUserStatus, defaultBody)
	if statusErr == nil {
		status, _ = idekit.DecodeJSONObject(statusData)
	}
	quotaData, quotaErr := post(ctx, ep, pathQuotaSummary, map[string]any{"forceRefresh": true})
	if quotaErr == nil {
		if res, err := parseQuotaSummary(quotaData, status); err == nil {
			return res, nil
		}
	}
	if status != nil {
		return parseUserStatus(status)
	}
	if quotaErr != nil {
		return nil, fmt.Errorf("%s: %w", ep.url, quotaErr)
	}
	if statusErr != nil {
		return nil, fmt.Errorf("%s: %w", ep.url, statusErr)
	}
	return nil, fmt.Errorf("no response from %s", ep.url)
}

// runAgyUsage invokes `agy -p /usage --output-format json` in a private temp dir
// with stubbed `open`/`xdg-open` and `AGY_CLI_DISABLE_AUTO_UPDATE=true` so an
// unauthenticated CLI cannot pop open a browser window or stall on auto-update.
func runAgyUsage(ctx context.Context, bin string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "tally-agy-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	stub := []byte("#!/bin/sh\nexit 1\n")
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), stub, 0o700); err != nil {
			return "", err
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, "-p", "/usage", "--output-format", "json", "--print-timeout", "25s")
	cmd.Dir = tmpDir
	cmd.Stdin = nil
	cmd.Env = agyEnv(tmpDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}

	var authRequired atomic.Bool
	onAuth := func() {
		if authRequired.CompareAndSwap(false, true) {
			cancel()
		}
	}
	var out cappedBuffer
	out.max = 4 << 20
	stdoutW := &authWatchWriter{dst: &out, onAuth: onAuth}
	stderrW := &authWatchWriter{onAuth: onAuth}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		return "", err
	}
	err = cmd.Wait()
	if authRequired.Load() {
		return "", fmt.Errorf("agy is not logged in; run `agy` to authenticate")
	}
	if runCtx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("agy timed out after 30s")
	}
	if err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func agyEnv(tmpDir string) []string {
	path := os.Getenv("PATH")
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if !strings.Contains(path, d) {
			path += string(os.PathListSeparator) + d
		}
	}
	if path == "" {
		path = tmpDir
	} else {
		path = tmpDir + string(os.PathListSeparator) + path
	}
	overrides := map[string]string{
		"PATH":                        path,
		"BROWSER":                     filepath.Join(tmpDir, "open"),
		"AGY_CLI_DISABLE_AUTO_UPDATE": "true",
		"NO_COLOR":                    "1",
		"CI":                          "1",
	}
	var env []string
	for _, entry := range os.Environ() {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, drop := overrides[k]; drop {
				continue
			}
		}
		env = append(env, entry)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() < b.max {
		n := min(len(p), b.max-b.buf.Len())
		b.buf.Write(p[:n])
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.buf.String() }

// authWatchWriter scans streaming CLI output for interactive OAuth login prompts
// so unauthenticated `agy -p /usage` runs abort immediately instead of hanging
// for agy's 60s login timeout.
type authWatchWriter struct {
	mu     sync.Mutex
	tail   string
	dst    io.Writer
	onAuth func()
}

func (w *authWatchWriter) Write(p []byte) (int, error) {
	if w.dst != nil {
		_, _ = w.dst.Write(p)
	}
	w.mu.Lock()
	combined := w.tail + strings.ToLower(string(p))
	if len(combined) > 512 {
		w.tail = combined[len(combined)-256:]
	} else {
		w.tail = combined
	}
	w.mu.Unlock()

	for _, marker := range []string{
		"authentication required",
		"waiting for authentication",
		"please visit the url to log in",
	} {
		if strings.Contains(combined, marker) {
			w.onAuth()
			break
		}
	}
	return len(p), nil
}

func identity(status map[string]any) (email, plan string) {
	us := idekit.Obj(status["userStatus"])
	email = idekit.Str(us["email"])
	pi := idekit.Obj(idekit.Get(us, "planStatus", "planInfo"))
	plan = idekit.FirstStr(pi, "planDisplayName", "displayName", "productName", "planName", "planShortName")
	if t := idekit.Str(idekit.Get(us, "userTier", "name")); t != "" && plan == "" {
		plan = t
	}
	return
}

func codeOK(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case float64:
		return x == 0
	case string:
		l := strings.ToLower(x)
		return l == "ok" || l == "success" || l == "0"
	}
	return false
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func account(status map[string]any) *idekit.Builder {
	email, plan := identity(status)
	billing := core.BillingUnknown
	switch l := strings.ToLower(plan); {
	case strings.Contains(l, "free"):
		billing = core.BillingFree
	case plan != "":
		billing = core.BillingSubscription
	}
	return idekit.NewBuilder(id).Account(email, email, plan, billing, nil)
}

// parseCLIUsageReport parses `agy -p /usage --output-format json` stdout.
func parseCLIUsageReport(out string) (*core.Result, error) {
	root, err := idekit.DecodeJSONObject([]byte(out))
	if err != nil {
		return nil, fmt.Errorf("could not parse `agy -p /usage` JSON: %w", err)
	}
	if status := idekit.Str(root["status"]); status != "" && !strings.EqualFold(status, "SUCCESS") {
		return nil, fmt.Errorf("agy /usage returned status %q", status)
	}
	cmd := idekit.Obj(root["command"])
	if name := idekit.Str(cmd["name"]); name != "" && name != "usage" {
		return nil, fmt.Errorf("unexpected agy command %q", name)
	}
	data := idekit.Obj(cmd["data"])
	if data == nil {
		return nil, fmt.Errorf("agy /usage output missing command.data")
	}
	return parseQuotaSummaryMap(data, nil)
}

// parseQuotaSummary maps RetrieveUserQuotaSummary groups/buckets to limits.
func parseQuotaSummary(data []byte, status map[string]any) (*core.Result, error) {
	root, err := idekit.DecodeJSONObject(data)
	if err != nil {
		return nil, err
	}
	if !codeOK(root["code"]) {
		return nil, fmt.Errorf("quota summary error code")
	}
	payload := idekit.Obj(root["response"])
	if payload == nil {
		payload = idekit.Obj(root["summary"])
	}
	if payload == nil {
		payload = root
	}
	return parseQuotaSummaryMap(payload, status)
}

func parseQuotaSummaryMap(payload, status map[string]any) (*core.Result, error) {
	b := account(status)
	n := 0
	for _, g := range idekit.Arr(payload["groups"]) {
		gm := idekit.Obj(g)
		gname := idekit.FirstStr(gm, "displayName", "name")
		if gname == "" {
			gname = "Quota"
		}
		for _, bk := range idekit.Arr(gm["buckets"]) {
			bm := idekit.Obj(bk)
			bid := idekit.FirstStr(bm, "bucketId", "id")
			if bid == "" || idekit.Bool(bm["disabled"]) {
				continue
			}
			frac, ok := idekit.FirstNum(bm, "remainingFraction", "remaining_fraction")
			if !ok {
				rem := idekit.Obj(bm["remaining"])
				if frac, ok = idekit.FirstNum(rem, "remainingFraction", "remaining_fraction"); !ok && idekit.Str(rem["case"]) == "remainingFraction" {
					frac, ok = idekit.Num(rem["value"])
				}
			}
			if !ok {
				continue
			}
			bname := idekit.FirstStr(bm, "displayName", "name")
			if bname == "" {
				bname = bid
			}
			win := idekit.Str(bm["window"])
			if win == "" {
				win = bid
			}
			var reset *time.Time
			if rt := bm["resetTime"]; rt != nil {
				reset = idekit.TimeP(rt)
			} else if rt := bm["reset_time"]; rt != nil {
				reset = idekit.TimeP(rt)
			}
			b.Pct(slug(gname)+":"+slug(win), gname+" · "+bname, (1-frac)*100, reset)
			n++
		}
	}
	if n == 0 {
		return nil, fmt.Errorf("quota summary has no usable buckets")
	}
	return b.Result(), nil
}

// parseUserStatus maps GetUserStatus per-model quotaInfo to limits (older servers).
func parseUserStatus(status map[string]any) (*core.Result, error) {
	if !codeOK(status["code"]) {
		return nil, idekit.Errf(id, "GetUserStatus error")
	}
	b := account(status)
	n := 0
	for _, c := range idekit.Arr(idekit.Get(status, "userStatus", "cascadeModelConfigData", "clientModelConfigs")) {
		cm := idekit.Obj(c)
		q := idekit.Obj(cm["quotaInfo"])
		frac, ok := idekit.Num(q["remainingFraction"])
		if !ok {
			continue
		}
		label := idekit.Str(cm["label"])
		model := idekit.Str(idekit.Get(cm, "modelOrAlias", "model"))
		if label == "" {
			label = model
		}
		b.Pct("model:"+slug(firstNonEmpty(model, label)), label, (1-frac)*100, idekit.TimeP(q["resetTime"]))
		n++
	}
	if n == 0 {
		return nil, idekit.Errf(id, "no model quota in GetUserStatus")
	}
	return b.Result(), nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
