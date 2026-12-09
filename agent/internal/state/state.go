// Package state persists agent state under the state dir (~/.local/state/tally):
// last-uploaded bucket hashes/totals, per-provider sync cursors, last sync summary,
// and a process lock shared by `tally sync` and `tally daemon`.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Store is rooted at a state directory.
type Store struct{ Dir string }

// New creates (mkdir -p, 0700) a store.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

// Path joins a file name onto the state dir.
func (s *Store) Path(name string) string { return filepath.Join(s.Dir, name) }

// ReadJSON loads name into v; a missing file leaves v untouched and returns nil.
func (s *Store) ReadJSON(name string, v any) error {
	b, err := os.ReadFile(s.Path(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// WriteJSON atomically writes v (0600).
func (s *Store) WriteJSON(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFileAtomic(s.Path(name), b)
}

// WriteFileAtomic writes via temp file + rename with mode 0600.
func WriteFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

/* ───────── buckets ───────── */

// BucketRecord is what we remember about one usage bucket.
type BucketRecord struct {
	Hour         time.Time `json:"h"`
	Totals       Totals    `json:"t"`
	Hash         string    `json:"x"`           // hash of the current row
	UploadedHash string    `json:"u,omitempty"` // hash last accepted by the server
}

// Totals are the summed numbers of a bucket.
type Totals struct {
	Input      int64   `json:"i,omitempty"`
	Output     int64   `json:"o,omitempty"`
	CacheRead  int64   `json:"cr,omitempty"`
	CacheWrite int64   `json:"cw,omitempty"`
	Reasoning  int64   `json:"r,omitempty"`
	Requests   int64   `json:"n,omitempty"`
	CostUSD    float64 `json:"c,omitempty"`
}

// Buckets is the persisted bucket ledger, keyed by the runtime's bucket key.
type Buckets struct {
	Server string                   `json:"server,omitempty"` // server+device the hashes belong to
	Items  map[string]*BucketRecord `json:"items"`
}

const bucketsFile = "buckets.json"

// LoadBuckets reads the ledger; if it belongs to a different server/device it is reset.
func (s *Store) LoadBuckets(owner string) (*Buckets, error) {
	b := &Buckets{}
	err := s.ReadJSON(bucketsFile, b)
	if b.Items == nil {
		b.Items = map[string]*BucketRecord{}
	}
	dropNilItems(b)
	if b.Server != owner {
		for _, r := range b.Items {
			r.UploadedHash = ""
		}
		b.Server = owner
	}
	return b, err
}

// SaveBuckets writes the ledger.
func (s *Store) SaveBuckets(b *Buckets) error { return s.WriteJSON(bucketsFile, b) }

// ResetUploaded forgets which buckets the server has (forces a full re-upload).
func (s *Store) ResetUploaded() error {
	b := &Buckets{}
	if err := s.ReadJSON(bucketsFile, b); err != nil {
		return err
	}
	if b.Items == nil {
		return nil
	}
	dropNilItems(b)
	for _, r := range b.Items {
		r.UploadedHash = ""
	}
	return s.SaveBuckets(b)
}

// dropNilItems removes null entries (a hand-edited or corrupt buckets.json can hold
// {"items":{"k":null}}); every caller dereferences the records, so a nil one would
// crash every sync with no way to recover short of deleting the file.
func dropNilItems(b *Buckets) {
	for k, r := range b.Items {
		if r == nil {
			delete(b.Items, k)
		}
	}
}

// Prune drops buckets older than cutoff.
func (b *Buckets) Prune(cutoff time.Time) int {
	n := 0
	for k, r := range b.Items {
		if r.Hour.Before(cutoff) {
			delete(b.Items, k)
			n++
		}
	}
	return n
}

/* ───────── providers ───────── */

// ProviderState is per-provider bookkeeping.
type ProviderState struct {
	LastSuccess time.Time `json:"last_success,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	LastRun     time.Time `json:"last_run,omitempty"`
	// Rescan is the provider's core.Info.Rescan as of LastSuccess.
	Rescan int `json:"rescan,omitempty"`
}

const providersFile = "providers.json"

// LoadProviders reads per-provider state.
func (s *Store) LoadProviders() (map[string]*ProviderState, error) {
	m := map[string]*ProviderState{}
	err := s.ReadJSON(providersFile, &m)
	if m == nil {
		m = map[string]*ProviderState{}
	}
	return m, err
}

// SaveProviders writes per-provider state.
func (s *Store) SaveProviders(m map[string]*ProviderState) error {
	return s.WriteJSON(providersFile, m)
}

/* ───────── last sync ───────── */

// ProviderSummary summarises one provider's run.
type ProviderSummary struct {
	ID       string `json:"id"`
	Events   int    `json:"events"`
	Buckets  int    `json:"buckets"`
	Limits   int    `json:"limits"`
	Accounts int    `json:"accounts"`
	Error    string `json:"error,omitempty"`
	Millis   int64  `json:"ms"`
}

// LastSync is the summary of the last sync attempt.
type LastSync struct {
	At             time.Time         `json:"at"`
	OK             bool              `json:"ok"`
	Error          string            `json:"error,omitempty"`
	DryRun         bool              `json:"dry_run,omitempty"`
	UploadedUsage  int               `json:"uploaded_usage"`
	UploadedLimits int               `json:"uploaded_limits"`
	Accounts       int               `json:"accounts"`
	ChangedBuckets int               `json:"changed_buckets"`
	TotalBuckets   int               `json:"total_buckets"`
	Providers      []ProviderSummary `json:"providers"`
	LastSuccessAt  time.Time         `json:"last_success_at,omitempty"`
}

const lastSyncFile = "last_sync.json"

// LoadLastSync reads the last sync summary (nil if none).
func (s *Store) LoadLastSync() (*LastSync, error) {
	l := &LastSync{}
	if _, err := os.Stat(s.Path(lastSyncFile)); err != nil {
		return nil, nil
	}
	if err := s.ReadJSON(lastSyncFile, l); err != nil {
		return nil, err
	}
	return l, nil
}

// SaveLastSync writes the summary.
func (s *Store) SaveLastSync(l *LastSync) error { return s.WriteJSON(lastSyncFile, l) }

/* ───────── lock ───────── */

// Lock is an exclusive flock on <state>/tally.lock.
type Lock struct{ f *os.File }

// ErrLocked is returned when another tally process holds the lock past the wait.
var ErrLocked = errors.New("another tally sync is running")

// AcquireLock takes the lock, waiting up to wait.
func (s *Store) AcquireLock(wait time.Duration) (*Lock, error) {
	f, err := os.OpenFile(s.Path("tally.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{f: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrLocked
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Release frees the lock.
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
}
