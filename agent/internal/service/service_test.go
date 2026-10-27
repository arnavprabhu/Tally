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
	if strings.Contains(u, "HOME=") {
		t.Error("user unit should inherit HOME from the user manager")
	}
	sys := SystemdSystemUnit(s)
	for _, want := range []string{"WantedBy=multi-user.target", "Environment=HOME=/Users/me", "Restart=always"} {
		if !strings.Contains(sys, want) {
			t.Errorf("system unit missing %q\n%s", want, sys)
		}
	}
	s.Env["TALLY_SERVER"] = "https://it's"
	c := CronLine(s)
	for _, want := range []string{"@reboot env ", `'PATH=/usr/bin:/bin'`, `'TALLY_SERVER=https://it'\''s'`,
		"'/Users/me/.local/bin/tally' daemon >> '/Users/me/.local/state/tally/agent.log' 2>&1 # tally-agent"} {
		if !strings.Contains(c, want) {
			t.Errorf("cron line missing %q\n%s", want, c)
		}
	}
}

func TestCrontabFilter(t *testing.T) {
	tab := "0 * * * * backup\n@reboot env '/x/tally' daemon # tally-agent\n\nMAILTO=me\n"
	got := withoutTally(tab)
	if len(got) != 2 || got[0] != "0 * * * * backup" || got[1] != "MAILTO=me" {
		t.Fatalf("withoutTally = %q", got)
	}
}

func TestStatusNotInstalled(t *testing.T) {
	st := GetStatus(t.TempDir(), t.TempDir())
	if st.Running || st.Mode == ModeLaunchd || (st.Mode == ModeSystemdUser) {
		t.Fatalf("fresh home reported an install: %+v", st)
	}
	if pid := RunningDaemonPID(t.TempDir()); pid != 0 {
		t.Fatalf("pid %d for empty state dir", pid)
	}
}

// A newline or %-specifier in an inherited path/env must not inject unit directives.
func TestSystemdUnitInjection(t *testing.T) {
	s := Spec{Executable: "/home/me/bin/tal%ly", StateDir: "/tmp/x\nExecStartPre=/bin/evil", Home: "/home/me",
		Env: map[string]string{"TALLY_SERVER": "https://a\nExecStartPre=/bin/evil"}}
	u := SystemdUnit(s)
	for _, line := range strings.Split(u, "\n") {
		if strings.HasPrefix(line, "ExecStartPre") {
			t.Fatalf("injected directive:\n%s", u)
		}
	}
	if !strings.Contains(u, "ExecStart=/home/me/bin/tal%%ly daemon") {
		t.Fatalf("%% not escaped:\n%s", u)
	}
	if strings.Contains(u, "StandardOutput=") {
		t.Fatalf("control-char log path must fall back to the journal:\n%s", u)
	}
	if err := s.validate(); err == nil {
		t.Fatal("Install must refuse control characters")
	}
	if c := CronLine(Spec{Executable: "/b/tal%ly", StateDir: "/s"}); !strings.Contains(c, `tal\%ly`) {
		t.Fatalf("cron %% not escaped: %s", c)
	}
}
