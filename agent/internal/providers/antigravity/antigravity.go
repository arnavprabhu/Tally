// Package antigravity reports Google Antigravity model quota (Gemini / Claude+GPT
// five-hour and weekly groups) by talking to the local language server that the
// Antigravity app, IDE extension or `agy` CLI runs on 127.0.0.1 — the same local
// endpoints the app's own UI uses (RetrieveUserQuotaSummary, GetUserStatus). The CSRF
// token is read from the server's command line (`ps`), ports via `lsof`. No OAuth
// tokens are read or refreshed. Data is only available while Antigravity/agy is running.
// Port of CodexBar Providers/Antigravity (local probe; OAuth + `agy -p` print mode not ported).
package antigravity

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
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
)

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Antigravity",
			Kinds:       []core.Kind{core.KindLocalAuth},
			DefaultOn:   true,
			Description: "Antigravity model quota (5-hour / weekly groups) and plan",
			Docs:        "Reads the local Antigravity/agy language server while the app or `agy` is running (CSRF token from its command line)",
		},
		DetectFn: func(env *core.Env) bool {
			h := idekit.Home(env)
			return idekit.AnyExists("/Applications/Antigravity.app", filepath.Join(h, "Applications", "Antigravity.app"),
				filepath.Join(h, ".gemini", "antigravity"), filepath.Join(h, ".local", "bin", "agy"))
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
	out, err := listProcesses(ctx)
	if err != nil {
		return nil, idekit.Errf(id, "ps: %v", err)
	}
	servers := parseProcesses(out)
	if len(servers) == 0 {
		return nil, idekit.Errf(id, "Antigravity app / agy is not running (quota is read from its local server)")
	}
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
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no listening port found")
	}
	return nil, idekit.Errf(id, "local server unreachable: %v", lastErr)
}

func fetch(ctx context.Context, ep endpoint) (*core.Result, error) {
	var status map[string]any
	if data, err := post(ctx, ep, pathUserStatus, defaultBody); err == nil {
		status, _ = idekit.DecodeJSONObject(data)
	}
	if data, err := post(ctx, ep, pathQuotaSummary, map[string]any{"forceRefresh": true}); err == nil {
		if res, err := parseQuotaSummary(data, status); err == nil {
			return res, nil
		}
	}
	if status == nil {
		return nil, fmt.Errorf("no response from %s", ep.url)
	}
	return parseUserStatus(status)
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
			frac, ok := idekit.Num(bm["remainingFraction"])
			if !ok {
				rem := idekit.Obj(bm["remaining"])
				if frac, ok = idekit.Num(rem["remainingFraction"]); !ok && idekit.Str(rem["case"]) == "remainingFraction" {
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
			b.Pct(slug(gname)+":"+slug(win), gname+" · "+bname, (1-frac)*100, idekit.TimeP(bm["resetTime"]))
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
