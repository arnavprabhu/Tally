package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirs(t *testing.T) {
	t.Setenv("TALLY_CONFIG_DIR", "")
	t.Setenv("TALLY_STATE_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	t.Setenv("XDG_STATE_HOME", "/x/state")
	if Dir() != "/x/cfg/tally" || StateDir() != "/x/state/tally" {
		t.Fatalf("xdg: %s %s", Dir(), StateDir())
	}
	t.Setenv("TALLY_CONFIG_DIR", "/a")
	t.Setenv("TALLY_STATE_DIR", "/b")
	if Dir() != "/a" || StateDir() != "/b" || Path() != "/a/config.json" {
		t.Fatalf("override: %s %s", Dir(), StateDir())
	}
	t.Setenv("TALLY_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	home, _ := os.UserHomeDir()
	if Dir() != filepath.Join(home, ".config", "tally") {
		t.Fatalf("default: %s", Dir())
	}
}

func TestLoadSaveRoundtrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TALLY_CONFIG_DIR", dir)
	c, err := Load()
	if err != nil || c.Token != "" || c.Providers == nil {
		t.Fatalf("empty load: %+v %v", c, err)
	}
	c.Server = "https://example.test"
	c.Token = "tly_abc"
	c.DeviceID = "dev-1"
	c.SyncIntervalSeconds = 120
	c.SetEnabled("cursor", false)
	c.Provider("openrouter").APIKey = "sk-or-123456789"
	c.Provider("openrouter").Options = map[string]string{"x": "y"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	c2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c2.Server != c.Server || c2.Token != c.Token || c2.DeviceID != "dev-1" || c2.SyncIntervalSeconds != 120 {
		t.Fatalf("roundtrip mismatch: %+v", c2)
	}
	if c2.Enabled("cursor", true) {
		t.Fatal("cursor should be disabled")
	}
	if !c2.Enabled("claude", true) || c2.Enabled("claude", false) {
		t.Fatal("default enablement should follow def")
	}
	if c2.Options("openrouter")["x"] != "y" {
		t.Fatal("options lost")
	}
}

func TestEnvOverridesAndKeys(t *testing.T) {
	t.Setenv("TALLY_CONFIG_DIR", t.TempDir())
	c, _ := Load()
	c.Server = "https://cfg.test"
	c.Token = "cfgtoken"
	t.Setenv("TALLY_SERVER", "")
	t.Setenv("TALLY_TOKEN", "")
	if c.ServerURL("https://def.test") != "https://cfg.test" || c.AuthToken() != "cfgtoken" {
		t.Fatal("config values")
	}
	t.Setenv("TALLY_SERVER", "https://env.test/")
	t.Setenv("TALLY_TOKEN", "envtoken")
	if c.ServerURL("https://def.test") != "https://env.test" || c.AuthToken() != "envtoken" {
		t.Fatal("env overrides")
	}
	c.Server = ""
	t.Setenv("TALLY_SERVER", "")
	if c.ServerURL("https://def.test") != "https://def.test" {
		t.Fatal("default server")
	}

	t.Setenv("MY_KEY_A", "")
	t.Setenv("MY_KEY_B", "from-env")
	if k, src := c.APIKey("p", []string{"MY_KEY_A", "MY_KEY_B"}); k != "from-env" || src != "MY_KEY_B" {
		t.Fatalf("env key: %q %q", k, src)
	}
	c.Provider("p").APIKey = "from-config"
	if k, src := c.APIKey("p", []string{"MY_KEY_B"}); k != "from-config" || src != "config" {
		t.Fatalf("config key wins: %q %q", k, src)
	}
}

func TestMask(t *testing.T) {
	if m := Mask("sk-or-v1-abcdefghijklmnop1234"); m != "sk-or-…1234" {
		t.Fatalf("mask %q", m)
	}
	if m := Mask("short"); m != "•••••" {
		t.Fatalf("mask short %q", m)
	}
}

func TestCheckServerURL(t *testing.T) {
	for _, ok := range []string{"https://tally.example.com", "https://x.dev/sub", "http://localhost:3000", "http://127.0.0.1:1", "http://[::1]:8080"} {
		if err := CheckServerURL(ok); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://tally.example.com", "http://localhost.attacker.example", "http://127.0.0.1.nip.io", "ftp://x", "https://u:p@x", "https://x?y=1", "x.com", "", "javascript:alert(1)"} {
		if err := CheckServerURL(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
