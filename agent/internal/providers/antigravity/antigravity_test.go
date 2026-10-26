package antigravity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestParseProcessesAndPorts(t *testing.T) {
	ps := ` 101 /Applications/Antigravity.app/Contents/Resources/bin/language_server_macos_arm --app_data_dir antigravity --csrf_token abc-123 --extension_server_port 52100 --extension_server_csrf_token ext-9
 102 /usr/bin/language_server --random
 103 /Users/x/.local/bin/agy
 104 /Applications/Antigravity.app/Contents/Resources/bin/language_server_macos_arm --app_data_dir antigravity
`
	s := parseProcesses(ps)
	if len(s) != 2 || s[0].csrf != "abc-123" || s[0].extPort != 52100 || s[0].extCSRF != "ext-9" || !s[1].cli {
		t.Fatalf("%+v", s)
	}
	ports := parsePorts("language 101 me 12u IPv4 0x1 0t0 TCP 127.0.0.1:52101 (LISTEN)\nlanguage 101 me 13u IPv4 0x2 0t0 TCP 127.0.0.1:52102 (LISTEN)\n")
	if len(ports) != 2 || ports[0] != 52101 {
		t.Fatal(ports)
	}
}

func TestCollectViaExtensionPort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Codeium-Csrf-Token") != "ext-9" {
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case pathUserStatus:
			io.WriteString(w, `{"userStatus":{"email":"me@gmail.test","planStatus":{"planInfo":{"planName":"Google AI Pro"}}}}`)
		case pathQuotaSummary:
			if body["forceRefresh"] != true {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"response":{"groups":[
			 {"displayName":"Gemini Models","buckets":[{"bucketId":"g5h","displayName":"Five-hour limit","remainingFraction":0.75,"resetTime":"2026-10-26T18:00:00Z","window":"five_hour"},{"bucketId":"gw","displayName":"Weekly limit","remaining":{"case":"remainingFraction","value":0.4},"window":"weekly"}]},
			 {"displayName":"Claude and GPT models","buckets":[{"bucketId":"cw","displayName":"Weekly limit","remainingFraction":1,"window":"weekly"},{"bucketId":"off","disabled":true,"remainingFraction":0}]}]}}`)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	listProcesses = func(context.Context) (string, error) {
		return " 7 /x/antigravity/bin/language_server --csrf_token main --extension_server_port " + strconv.Itoa(port) + " --extension_server_csrf_token ext-9\n", nil
	}
	listPorts = func(context.Context, int) (string, error) { return "", nil }
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "me@gmail.test" || res.Accounts[0].PlanName != "Google AI Pro" || len(res.Limits) != 3 {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if l := res.Limits[0]; l.Window != "gemini_models:five_hour" || *l.UsedPercent != 25 || l.ResetsAt == nil {
		t.Fatalf("%+v", l)
	}
	if *res.Limits[1].UsedPercent != 60 || *res.Limits[2].UsedPercent != 0 {
		t.Fatalf("%+v", res.Limits)
	}
}

func TestUserStatusFallback(t *testing.T) {
	st := map[string]any{}
	json.Unmarshal([]byte(`{"userStatus":{"email":"a@b","cascadeModelConfigData":{"clientModelConfigs":[{"label":"Claude Sonnet","modelOrAlias":{"model":"MODEL_CLAUDE"},"quotaInfo":{"remainingFraction":0.2}}]}}}`), &st)
	res, err := parseUserStatus(st)
	if err != nil || *res.Limits[0].UsedPercent != 80 || res.Limits[0].Window != "model:model_claude" {
		t.Fatal(err, res)
	}
}
