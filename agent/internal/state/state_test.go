package state

import (
	"errors"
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
