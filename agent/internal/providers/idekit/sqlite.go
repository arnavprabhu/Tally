package idekit

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf16"

	_ "modernc.org/sqlite" // pure-Go SQLite driver ("sqlite")
)

// OpenSQLiteRO opens a SQLite database strictly read-only without creating any
// file next to it. When the DB has an active WAL (-wal sidecar), the db and its
// sidecars are copied to a private temp dir so the WAL is replayed on the copy;
// otherwise the original is opened with immutable=1. The returned cleanup func
// closes the DB and removes any temp copy.
func OpenSQLiteRO(path string) (*sql.DB, func(), error) {
	if !Exists(path) {
		return nil, func() {}, os.ErrNotExist
	}
	if Exists(path + "-wal") {
		return openCopy(path)
	}
	db, err := sql.Open("sqlite", "file:"+uriPath(path)+"?mode=ro&immutable=1")
	if err == nil {
		if err = db.Ping(); err == nil {
			return db, func() { db.Close() }, nil
		}
		db.Close()
	}
	return openCopy(path)
}

func uriPath(p string) string {
	u := url.URL{Path: p}
	return u.EscapedPath()
}

func openCopy(path string) (*sql.DB, func(), error) {
	dir, err := os.MkdirTemp("", "tally-sqlite-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	dst := filepath.Join(dir, filepath.Base(path))
	if err := copyFile(path, dst); err != nil {
		cleanup()
		return nil, func() {}, err
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if Exists(path + suf) {
			_ = copyFile(path+suf, dst+suf)
		}
	}
	db, err := sql.Open("sqlite", "file:"+uriPath(dst))
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		cleanup()
		return nil, func() {}, err
	}
	return db, func() { db.Close(); cleanup() }, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// itemCache memoizes ReadItemTable per (path, keys), invalidated when the size or
// mtime of the db or its -wal changes. A WAL-mode state.vscdb (Windsurf's can be
// hundreds of MB) is otherwise copied in full on every collect to read one key.
var itemCache = struct {
	sync.Mutex
	m map[string]itemCacheEntry
}{m: map[string]itemCacheEntry{}}

type itemCacheEntry struct {
	sig  string
	vals map[string]string
}

// dbSignature fingerprints a SQLite db and its WAL by size and mtime.
func dbSignature(path string) string {
	var b strings.Builder
	for _, p := range []string{path, path + "-wal"} {
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%d:%d;", st.Size(), st.ModTime().UnixNano())
		} else {
			b.WriteString("-;")
		}
	}
	return b.String()
}

func copyVals(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ReadItemTable reads keys from a VS Code-style state.vscdb `ItemTable`.
// Missing keys are omitted from the result. Results are cached while the db and
// its WAL are unchanged.
func ReadItemTable(path string, keys ...string) (map[string]string, error) {
	ck := path + "\x00" + strings.Join(keys, "\x00")
	sig := dbSignature(path)
	itemCache.Lock()
	ent, ok := itemCache.m[ck]
	itemCache.Unlock()
	if ok && ent.sig == sig {
		return copyVals(ent.vals), nil
	}
	out, err := readItemTable(path, keys...)
	if err == nil {
		itemCache.Lock()
		itemCache.m[ck] = itemCacheEntry{sig: sig, vals: copyVals(out)}
		itemCache.Unlock()
	}
	return out, err
}

func readItemTable(path string, keys ...string) (map[string]string, error) {
	db, cleanup, err := OpenSQLiteRO(path)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	out := map[string]string{}
	for _, k := range keys {
		var raw any
		err := db.QueryRow("SELECT value FROM ItemTable WHERE key = ? LIMIT 1", k).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("read %s: %w", filepath.Base(path), err)
		}
		if s, ok := DecodeSQLiteText(raw); ok && s != "" {
			out[k] = s
		}
	}
	return out, nil
}

// DecodeSQLiteText decodes a TEXT/BLOB column; BLOBs may be UTF-8 or BOM-less UTF-16LE.
func DecodeSQLiteText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return strings.Trim(x, "\x00"), true
	case []byte:
		return decodeBlob(x), true
	case nil:
		return "", false
	}
	return fmt.Sprint(v), true
}

func decodeBlob(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		return utf16le(b[2:])
	}
	if len(b) >= 4 && len(b)%2 == 0 && b[1] == 0 && b[3] == 0 && b[0] != 0 {
		return utf16le(b)
	}
	return strings.Trim(string(b), "\x00")
}

func utf16le(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return strings.Trim(string(utf16.Decode(u)), "\x00")
}
