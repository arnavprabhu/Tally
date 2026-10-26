package upload

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func noSleep(context.Context, time.Duration) error { return nil }

func TestDeviceLoginFlow(t *testing.T) {
	var polls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("bad request %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		if ua := r.Header.Get("User-Agent"); ua != "tally-agent/0.1.0 (darwin/arm64)" {
			t.Errorf("UA %q", ua)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/device/start":
			for _, k := range []string{"client_name", "hostname", "os", "arch", "agent_version"} {
				if _, ok := body[k]; !ok {
					t.Errorf("start body missing %s: %v", k, body)
				}
			}
			io.WriteString(w, `{"device_code":"dc123","user_code":"ABCD-EFGH","verification_uri":"http://x/device","verification_uri_complete":"http://x/device?code=ABCD-EFGH","expires_in":900,"interval":3}`)
		case "/api/device/poll":
			if body["device_code"] != "dc123" {
				t.Errorf("poll body %v", body)
			}
			if atomic.AddInt32(&polls, 1) < 3 {
				w.WriteHeader(428)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"token":"tly_tok","device_id":"dev-uuid","user":{"email":"me@x.com","name":"Me"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "", "tally-agent/0.1.0 (darwin/arm64)")
	c.Sleep = noSleep
	ds, err := c.StartDevice(context.Background(), "tally-agent", "0.1.0", Device{"h", "darwin", "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if ds.UserCode != "ABCD-EFGH" || ds.Interval != 3 {
		t.Fatalf("start: %+v", ds)
	}
	res, err := c.WaitForToken(context.Background(), ds)
	if err != nil {
		t.Fatal(err)
	}
	if res.Token != "tly_tok" || res.DeviceID != "dev-uuid" || res.User.Email != "me@x.com" || polls != 3 {
		t.Fatalf("poll: %+v polls=%d", res, polls)
	}
}

func TestPollErrors(t *testing.T) {
	for status, want := range map[int]error{403: ErrDenied, 410: ErrExpired, 428: ErrPending} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":"x"}`)
		}))
		c := New(srv.URL, "", "ua")
		_, err := c.PollDevice(context.Background(), "d")
		if !errors.Is(err, want) {
			t.Errorf("status %d: got %v want %v", status, err, want)
		}
		srv.Close()
	}
}

func TestIngestRetriesAndAuth(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tly_good" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"unauthorized"}`)
			return
		}
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, `{"ok":true,"accepted":{"usage":0,"limits":0},"server_time":"2026-10-26T00:00:00Z"}`)
	}))
	defer srv.Close()

	c := New(srv.URL, "tly_good", "ua")
	c.Sleep = noSleep
	res, err := c.Ingest(context.Background(), Payload{})
	if err != nil || !res.OK || calls != 3 {
		t.Fatalf("ingest: %+v %v calls=%d", res, err, calls)
	}
	c.Token = "tly_bad"
	if _, err := c.Ingest(context.Background(), Payload{}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want ErrUnauthorized, got %v", err)
	}
}

func TestChunk(t *testing.T) {
	p := Payload{AgentVersion: "v", Accounts: []core.Account{{Provider: "claude"}}}
	for i := 0; i < 12; i++ {
		p.Usage = append(p.Usage, UsageRow{Requests: int64(i)})
	}
	for i := 0; i < 3; i++ {
		p.Limits = append(p.Limits, LimitRow{Window: "w"})
	}
	chunks := Chunk(p, 5, 2)
	if len(chunks) != 3 {
		t.Fatalf("chunks %d", len(chunks))
	}
	total := 0
	for i, c := range chunks {
		if len(c.Accounts) != 1 || len(c.Usage) > 5 || len(c.Limits) > 2 {
			t.Fatalf("chunk %d: %d usage %d limits", i, len(c.Usage), len(c.Limits))
		}
		total += len(c.Usage)
	}
	if total != 12 || chunks[2].Usage[1].Requests != 11 {
		t.Fatal("rows lost or reordered")
	}
	empty := Chunk(Payload{}, 0, 0)
	if len(empty) != 1 || empty[0].Usage == nil || empty[0].Limits == nil || empty[0].Accounts == nil {
		t.Fatal("empty payload should be one chunk with [] arrays")
	}
	b, _ := json.Marshal(empty[0])
	if string(b) != `{"agent_version":"","device":{"hostname":"","os":"","arch":""},"accounts":[],"usage":[],"limits":[]}` {
		t.Fatalf("json %s", b)
	}
}

func TestLimitFromCore(t *testing.T) {
	ts := time.Date(2026, 10, 26, 18, 0, 0, 0, time.FixedZone("x", 3600))
	r := LimitFromCore(core.Limit{Provider: "claude", Window: "session", UsedPercent: core.F64(42.5), Unit: "percent", ResetsAt: &ts})
	b, _ := json.Marshal(r)
	want := `{"provider":"claude","account_key":"","window":"session","label":"","used_percent":42.5,"used":null,"limit":null,"unit":"percent","resets_at":"2026-10-26T17:00:00Z"}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}
