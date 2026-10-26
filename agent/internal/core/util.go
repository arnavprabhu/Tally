package core

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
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
