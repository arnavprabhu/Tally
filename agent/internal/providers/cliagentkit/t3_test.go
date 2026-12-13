package cliagentkit

import (
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/cliagentkit/kittest"
)

func TestT3OpenCodeDataHomes(t *testing.T) {
	home := t.TempDir()
	kittest.Write(t, filepath.Join(home, ".t3", "userdata", "settings.json"), `{
	  "providerInstances": {
	    "opencode": {"driver": "opencode"},
	    "opencode_go_2": {"driver": "opencode", "environment": [
	      {"name": "XDG_STATE_HOME", "value": "~/state-go2"},
	      {"name": "XDG_DATA_HOME", "value": "~/.local/share/opencode-go2"}
	    ]},
	    "opencode_go_3": {"driver": "opencode", "environment": {"XDG_DATA_HOME": "../opencode-go2"}},
	    "cursor": {"driver": "cursor", "environment": [
	      {"name": "XDG_DATA_HOME", "value": "/tmp/cursor-data"}
	    ]}
	  }
	}`)
	got := T3OpenCodeDataHomes(home)
	want := []string{filepath.Join(home, ".local", "share", "opencode-go2")}
	if len(got) != len(want) {
		t.Fatalf("homes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("home %d = %q, want %q", i, got[i], want[i])
		}
	}

	// Missing settings: nothing.
	if got := T3OpenCodeDataHomes(t.TempDir()); got != nil {
		t.Errorf("no settings: %v", got)
	}
	// Broken JSON: nothing.
	home2 := t.TempDir()
	kittest.Write(t, filepath.Join(home2, ".t3", "userdata", "settings.json"), `{`)
	if got := T3OpenCodeDataHomes(home2); got != nil {
		t.Errorf("broken settings: %v", got)
	}
}

func TestOpenCodeDBPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("OPENCODE_DB", "")
	kittest.Write(t, filepath.Join(home, ".t3", "userdata", "settings.json"), `{
	  "providerInstances": {
	    "opencode_go_2": {"driver": "opencode", "environment": [
	      {"name": "XDG_DATA_HOME", "value": "/data/go2"}
	    ]}
	  }
	}`)
	defaultDB := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	assertPaths := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("path %d = %q, want %q", i, got[i], want[i])
			}
		}
	}
	assertPaths(OpenCodeDBPaths(home, "OPENCODE_DB", true),
		defaultDB, filepath.Join("/data", "go2", "opencode", "opencode.db"))
	assertPaths(OpenCodeDBPaths(home, "OPENCODE_DB", false), defaultDB)

	// An explicit OPENCODE_DB wins over both the default and the T3 instance.
	t.Setenv("OPENCODE_DB", "/custom/oc.db")
	assertPaths(OpenCodeDBPaths(home, "OPENCODE_DB", true), "/custom/oc.db")
	t.Setenv("OPENCODE_DB", "custom.db")
	assertPaths(OpenCodeDBPaths(home, "OPENCODE_DB", true),
		filepath.Join(home, ".local", "share", "opencode", "custom.db"))
}
