// Package cache implements core.FileCache: per-file parse results keyed by
// (provider, path, size, mtime), persisted as gob under the state dir.
package cache

import (
	"bytes"
	"encoding/gob"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

const formatVersion = 1

// Unused entries are dropped after this long.
const pruneAfter = 14 * 24 * time.Hour

type entry struct {
	Size     int64
	MTime    int64 // unix nanos
	Events   []core.UsageEvent
	LastUsed int64 // unix seconds
}

type fileData struct {
	Format  int
	Version string // agent version; cache is discarded when it changes (parsers may have changed)
	Entries map[string]*entry
}

// Cache is a persisted multi-provider file cache.
type Cache struct {
	mu      sync.Mutex
	path    string
	version string
	entries map[string]*entry
	dirty   bool
	now     func() time.Time
	Hits    int
	Misses  int
}

// Open loads the cache at path (missing/corrupt/old-version file → empty cache).
func Open(path, agentVersion string) *Cache {
	c := &Cache{path: path, version: agentVersion, entries: map[string]*entry{}, now: time.Now}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var fd fileData
	if gob.NewDecoder(bytes.NewReader(b)).Decode(&fd) != nil {
		return c
	}
	if fd.Format != formatVersion || fd.Version != agentVersion || fd.Entries == nil {
		c.dirty = true
		return c
	}
	c.entries = fd.Entries
	return c
}

// For returns a core.FileCache scoped to one provider (paths of different providers
// never collide, since each provider parses differently).
func (c *Cache) For(provider string) core.FileCache { return scoped{c: c, provider: provider} }

type scoped struct {
	c        *Cache
	provider string
}

func (s scoped) Events(path string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	return s.c.events(s.provider, path, parse)
}

func (c *Cache) events(provider, path string, parse func() ([]core.UsageEvent, error)) ([]core.UsageEvent, error) {
	st, err := os.Stat(path)
	if err != nil {
		// Let the parser report the error (or handle non-file sources).
		return parse()
	}
	key := provider + "\x00" + path
	size, mt := st.Size(), st.ModTime().UnixNano()
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && e.Size == size && e.MTime == mt {
		if now := c.now().Unix(); now-e.LastUsed > 86400 {
			e.LastUsed = now // only rewrite the file for LastUsed once a day
			c.dirty = true
		}
		c.Hits++
		ev := append([]core.UsageEvent(nil), e.Events...) // copy: callers may filter in place
		c.mu.Unlock()
		return ev, nil
	}
	c.Misses++
	c.mu.Unlock()

	ev, err := parse()
	if err != nil {
		return ev, err // don't cache failures
	}
	// Re-stat: if the file changed while parsing, don't cache this result.
	if st2, err2 := os.Stat(path); err2 != nil || st2.Size() != size || st2.ModTime().UnixNano() != mt {
		return ev, nil
	}
	c.mu.Lock()
	c.entries[key] = &entry{Size: size, MTime: mt, Events: append([]core.UsageEvent(nil), ev...), LastUsed: c.now().Unix()}
	c.dirty = true
	c.mu.Unlock()
	return ev, nil
}

// Len returns the number of cached files.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Save prunes stale entries and writes the cache if anything changed.
func (c *Cache) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := c.now().Add(-pruneAfter).Unix()
	for k, e := range c.entries {
		if e.LastUsed < cutoff {
			delete(c.entries, k)
			c.dirty = true
		}
	}
	if !c.dirty {
		return nil
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(fileData{Format: formatVersion, Version: c.version, Entries: c.entries}); err != nil {
		return err
	}
	if err := state.WriteFileAtomic(c.path, buf.Bytes()); err != nil {
		return err
	}
	c.dirty = false
	return nil
}

// Clear deletes the cache file.
func Clear(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
