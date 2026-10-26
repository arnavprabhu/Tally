package service

import (
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	s := Spec{Executable: "/Users/me/.local/bin/tally", StateDir: "/Users/me/.local/state/tally", Home: "/Users/me",
		Env: map[string]string{"PATH": "/usr/bin:/bin", "TALLY_SERVER": "https://a&b"}}
	p := LaunchdPlist(s)
	for _, want := range []string{
		"<string>com.tally.agent</string>", "<string>/Users/me/.local/bin/tally</string>", "<string>daemon</string>",
		"<key>RunAtLoad</key>\n  <true/>", "<key>KeepAlive</key>\n  <true/>",
		"<string>/Users/me/.local/state/tally/agent.log</string>", "https://a&amp;b",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("plist missing %q\n%s", want, p)
		}
	}
	u := SystemdUnit(s)
	for _, want := range []string{"ExecStart=/Users/me/.local/bin/tally daemon", "Restart=always", "WantedBy=default.target",
		"StandardOutput=append:/Users/me/.local/state/tally/agent.log", "Environment=PATH=/usr/bin:/bin"} {
		if !strings.Contains(u, want) {
			t.Errorf("unit missing %q\n%s", want, u)
		}
	}
}
