package core

import "testing"

func TestRedactPaths(t *testing.T) {
	home := "/Users/me"
	cases := map[string]string{
		"[grok] /Users/me/.grok/projects/%2Fclient/s1/updates.jsonl: bad line":     "[grok] updates.jsonl: bad line",
		"read quota file: open /home/bob/.config/x/quota.json: permission denied":  "read quota file: open quota.json: permission denied",
		"open /Users/me/Library/Application Support/Cursor/User/state.vscdb: busy": "open state.vscdb: busy",
		`parse "/var/folders/ab/T/x/y.db" failed`:                                  `parse "y.db" failed`,
		"copy /Users/me/a/b to /Volumes/Ext/c/d":                                   "copy b to d",
		"see ~/.codex/sessions/2026/rollout.jsonl":                                 "see rollout.jsonl",
		"log (/opt/data/me/secret/f.txt)":                                          "log (f.txt)",
		// Not user file paths: URLs, URL paths, plain words, already-basenames.
		"GET https://api.example.com/v1/credits: HTTP 401":    "GET https://api.example.com/v1/credits: HTTP 401",
		"openai /v1/organization/usage/completions: HTTP 403": "openai /v1/organization/usage/completions: HTTP 403",
		"claude: scan interrupted after 3/10 files":           "claude: scan interrupted after 3/10 files",
		"read state.vscdb: locked":                            "read state.vscdb: locked",
		"":                                                    "",
	}
	for in, want := range cases {
		if got := RedactPaths(in, home); got != want {
			t.Errorf("RedactPaths(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	// A custom home outside the usual roots is still redacted.
	if got := RedactPaths("x /srvhome/u/proj/f.go: y", "/srvhome/u"); got != "x f.go: y" {
		t.Errorf("custom home: %q", got)
	}
}
