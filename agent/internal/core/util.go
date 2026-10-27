package core

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
)

// AccountKey turns a raw provider account identifier (email, org id, user id) into the
// opaque key sent to the server. Returns "" for empty input.
func AccountKey(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])[:16]
}

// ProjectName reduces a path (cwd / repo root) to its basename. Never send full paths.
func ProjectName(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = strings.TrimRight(path, `/\`)
	base := filepath.Base(path)
	if base == "." || base == "/" || base == "" {
		return ""
	}
	return base
}

func F64(v float64) *float64 { return &v }

// userPathRoots are first path segments under which absolute paths are user data
// (home dirs, temp/cache dirs, mounts) rather than URL paths like /v1/usage.
var userPathRoots = map[string]bool{
	"Users": true, "home": true, "root": true, "Volumes": true, "private": true, "tmp": true,
	"var": true, "mnt": true, "media": true, "run": true, "opt": true, "srv": true,
	"Library": true, "Applications": true, "data": true, "workspace": true,
}

// pathRE matches an absolute (or ~/) path that starts a token. Segments may contain
// single spaces ("Application Support"); ':' ends a path (os.PathError's "open <p>: …").
var pathRE = regexp.MustCompile(`(^|[\s"'(\[=,<>])(~?(?:/[^/\s"'()\[\]<>,;:]+(?: [^/\s"'()\[\]<>,;:]+)*)+)`)

// RedactPaths replaces user file paths in a log/error message with their basename
// (SPEC: never log paths beyond the basename). home, if set, is always treated as a
// user root. URLs and URL paths (/v1/...) are left alone.
func RedactPaths(s, home string) string {
	if !strings.ContainsRune(s, '/') {
		return s
	}
	home = strings.TrimRight(home, "/")
	idx := pathRE.FindAllStringSubmatchIndex(s, -1)
	if idx == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		ps, pe := m[4], m[5]
		p := s[ps:pe]
		if !userPath(p, home) {
			continue
		}
		b.WriteString(s[last:ps])
		b.WriteString(p[strings.LastIndexByte(p, '/')+1:])
		last = pe
	}
	b.WriteString(s[last:])
	return b.String()
}

func userPath(p, home string) bool {
	if strings.Count(p, "/") < 2 {
		return false
	}
	if strings.HasPrefix(p, "~/") {
		return true
	}
	if home != "" && strings.HasPrefix(p, home+"/") {
		return true
	}
	first, _, _ := strings.Cut(p[1:], "/")
	return userPathRoots[first]
}
