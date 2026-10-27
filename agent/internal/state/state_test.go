package state

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestBucketsOwnerReset(t *testing.T) {
	s, _ := New(t.TempDir())
	b, err := s.LoadBuckets("srvA#dev1")
	if err != nil {
		t.Fatal(err)
	}
	b.Items["k"] = &BucketRecord{Hour: time.Now(), Hash: "h", UploadedHash: "h"}
	if err := s.SaveBuckets(b); err != nil {
		t.Fatal(err)
	}
	same, _ := s.LoadBuckets("srvA#dev1")
	if same.Items["k"].UploadedHash != "h" {
		t.Fatal("same owner should keep uploaded hashes")
	}
	other, _ := s.LoadBuckets("srvB#dev2")
	if other.Items["k"].UploadedHash != "" || other.Items["k"].Hash != "h" {
		t.Fatal("new owner must force re-upload but keep totals")
	}
}

func TestLock(t *testing.T) {
	s, _ := New(t.TempDir())
	l, err := s.AcquireLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcquireLock(300 * time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
	l.Release()
	l2, err := s.AcquireLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	l2.Release()
}

// A hand-edited/corrupt buckets.json with null items must not crash the sync
// (nil *BucketRecord deref) — null entries are treated as absent.
func TestBucketsNullItems(t *testing.T) {
	for _, owner := range []string{"other#dev", "srvA#dev1"} {
		s, _ := New(t.TempDir())
		raw := `{"server":"srvA#dev1","items":{"k":null,"ok":{"h":"2026-01-01T00:00:00Z","x":"h","u":"h"}}}`
		if err := os.WriteFile(s.Path(bucketsFile), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("LoadBuckets(%s) panicked: %v", owner, r)
				}
			}()
			b, err := s.LoadBuckets(owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := b.Items["k"]; ok {
				t.Fatal("null item should be dropped")
			}
			if b.Items["ok"] == nil {
				t.Fatal("valid item lost")
			}
			b.Prune(time.Now()) // must not deref nil either
		}()
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("ResetUploaded panicked: %v", r)
				}
			}()
			if err := s.ResetUploaded(); err != nil {
				t.Fatal(err)
			}
		}()
	}
}
