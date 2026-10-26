package vertexai

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestCollectServiceAccount(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	now := time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC)
	tokenCalls, monCalls := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			tokenCalls++
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || strings.Count(r.Form.Get("assertion"), ".") != 2 {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"access_token":"ya29.test","expires_in":3600}`)
		case strings.HasPrefix(r.URL.Path, "/v3/projects/my-proj/timeSeries"):
			monCalls++
			if r.Header.Get("Authorization") != "Bearer ya29.test" {
				w.WriteHeader(401)
				return
			}
			f := r.URL.Query().Get("filter")
			if strings.Contains(f, "token_count") {
				fmt.Fprint(w, `{"timeSeries":[
					{"metric":{"labels":{"type":"input"}},"resource":{"labels":{"model_user_id":"gemini-2.5-pro"}},"points":[
						{"interval":{"startTime":"2026-10-26T13:00:00Z","endTime":"2026-10-26T14:00:00Z"},"value":{"int64Value":"1200"}}]},
					{"metric":{"labels":{"type":"output"}},"resource":{"labels":{"model_user_id":"gemini-2.5-pro"}},"points":[
						{"interval":{"startTime":"2026-10-26T13:00:00Z","endTime":"2026-10-26T14:00:00Z"},"value":{"int64Value":"300"}}]}]}`)
				return
			}
			fmt.Fprint(w, `{"timeSeries":[{"metric":{"labels":{}},"resource":{"labels":{"model_user_id":"gemini-2.5-pro"}},"points":[
				{"interval":{"startTime":"2026-10-26T13:00:00Z","endTime":"2026-10-26T14:00:00Z"},"value":{"int64Value":"7"}}]}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	monitoringBase = srv.URL

	dir := t.TempDir()
	sa, _ := json.Marshal(map[string]string{"type": "service_account", "client_email": "x@my-proj.iam.gserviceaccount.com",
		"private_key": pemKey, "private_key_id": "k1", "token_uri": srv.URL + "/token", "project_id": "my-proj"})
	path := filepath.Join(dir, "sa.json")
	_ = os.WriteFile(path, sa, 0o600)
	for _, k := range []string{"GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "CLOUDSDK_CORE_PROJECT"} {
		t.Setenv(k, "")
	}

	env := &core.Env{Home: dir, Now: now, HTTP: srv.Client(), Options: map[string]string{"credentials_file": path}}
	p := &Provider{}
	if !p.Detect(env) {
		t.Fatal("detect")
	}
	res, err := p.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 || !res.Replace {
		t.Fatalf("events: %+v", res.Events)
	}
	e := res.Events[0]
	if e.Model != "gemini-2.5-pro" || e.Tokens != (core.Tokens{Input: 1200, Output: 300}) || e.Requests != 7 ||
		!e.Time.Equal(time.Date(2026, 10, 26, 13, 0, 0, 0, time.UTC)) || e.Source != core.SourceProviderAPI {
		t.Fatalf("event: %+v", e)
	}
	if res.Accounts[0].Label != "GCP my-proj" || res.Accounts[0].AccountKey != core.AccountKey("gcp:my-proj") {
		t.Fatalf("account: %+v", res.Accounts[0])
	}
	// throttled
	env.Now = now.Add(5 * time.Minute)
	if _, err := p.Collect(context.Background(), env); err != nil || tokenCalls != 1 || monCalls != 2 {
		t.Fatalf("throttle: token=%d mon=%d err=%v", tokenCalls, monCalls, err)
	}
}

func TestProjectFromGcloudConfig(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, ".config", "gcloud")
	_ = os.MkdirAll(filepath.Join(g, "configurations"), 0o755)
	_ = os.WriteFile(filepath.Join(g, "active_config"), []byte("work\n"), 0o644)
	_ = os.WriteFile(filepath.Join(g, "configurations", "config_work"), []byte("[core]\naccount = a@b.c\nproject = proj-from-gcloud\n"), 0o644)
	_ = os.WriteFile(filepath.Join(g, "application_default_credentials.json"), []byte(`{"type":"authorized_user","client_id":"c","client_secret":"s","refresh_token":"r","quota_project_id":"qp"}`), 0o600)
	for _, k := range []string{"GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "CLOUDSDK_CORE_PROJECT", "CLOUDSDK_CONFIG", "GOOGLE_APPLICATION_CREDENTIALS"} {
		t.Setenv(k, "")
	}
	env := &core.Env{Home: dir}
	a, err := loadADC(env)
	if err != nil {
		t.Fatal(err)
	}
	if got := resolveProject(env, a); got != "proj-from-gcloud" {
		t.Fatalf("project = %q", got)
	}
	if (&Provider{}).Detect(&core.Env{Home: t.TempDir()}) {
		t.Fatal("detect without ADC")
	}
}
