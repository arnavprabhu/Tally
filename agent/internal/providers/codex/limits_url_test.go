package codex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChatGPTBaseURLOverrideAllowlisted(t *testing.T) {
	home := t.TempDir()
	cfg := `chatgpt_base_url = "http://localhost.attacker.example/backend-api"` + "\n"
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	u := chatGPTUsageURL(home)
	if _, err := fetchWham(context.Background(), nil, u, "tok", "acct", time.Now()); err == nil {
		t.Fatalf("expected %s to be refused", u)
	}
	for _, bad := range []string{"https://chatgpt.com.attacker.example/backend-api/wham/usage", "https://attacker.example/api/codex/usage"} {
		if _, err := fetchWham(context.Background(), nil, bad, "tok", "", time.Now()); err == nil {
			t.Fatalf("expected %s to be refused", bad)
		}
	}
}
