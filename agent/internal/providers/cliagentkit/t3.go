package cliagentkit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// T3OpenCodeDataHomes lists T3 Code's private OpenCode data homes: every provider
// instance whose driver is "opencode" in ~/.t3/userdata/settings.json that overrides
// XDG_DATA_HOME for its OpenCode server. T3 Code runs one OpenCode server per instance,
// and an instance with its own data home keeps its history and credentials there
// instead of ~/.local/share/opencode.
func T3OpenCodeDataHomes(home string) []string {
	data, err := os.ReadFile(filepath.Join(home, ".t3", "userdata", "settings.json"))
	if err != nil {
		return nil
	}
	var s struct {
		ProviderInstances map[string]struct {
			Driver      string          `json:"driver"`
			Environment json.RawMessage `json:"environment"`
		} `json:"providerInstances"`
	}
	if json.Unmarshal(data, &s) != nil {
		return nil
	}
	ids := make([]string, 0, len(s.ProviderInstances))
	for id := range s.ProviderInstances {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		inst := s.ProviderInstances[id]
		if inst.Driver != "opencode" {
			continue
		}
		dir := ExpandHome(home, t3EnvValue(inst.Environment, "XDG_DATA_HOME"))
		if dir == "" || !filepath.IsAbs(dir) || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, dir)
	}
	return out
}

// t3EnvValue reads name from a T3 Code instance environment setting, which is either
// [{"name":…,"value":…}] or a plain {"NAME": "value"} object.
func t3EnvValue(raw json.RawMessage, name string) string {
	if len(raw) == 0 {
		return ""
	}
	var list []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &list) == nil {
		for _, e := range list {
			if e.Name == name {
				return strings.TrimSpace(e.Value)
			}
		}
		return ""
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) == nil {
		return strings.TrimSpace(m[name])
	}
	return ""
}
