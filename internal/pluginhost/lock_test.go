package pluginhost

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestFileLockReleaseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugin.lock")
	first, err := acquireFileLock(path)
	if err != nil {
		t.Fatalf("acquire first: %v", err)
	}
	if err := first.release(); err != nil {
		t.Fatalf("release first: %v", err)
	}
	if err := first.release(); err != nil {
		t.Fatalf("second release: %v", err)
	}
	if err := first.verify(); !errors.Is(err, ErrOwnershipLost) {
		t.Fatalf("verify after release = %v, want ErrOwnershipLost", err)
	}
	second, err := acquireFileLock(path)
	if err != nil {
		t.Fatalf("reacquire after release: %v", err)
	}
	if err := second.release(); err != nil {
		t.Fatalf("release second: %v", err)
	}
}

func TestFileLockSecondOwnerIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugin.lock")
	first, err := acquireFileLock(path)
	if err != nil {
		t.Fatalf("acquire first: %v", err)
	}
	defer first.release()
	second, err := acquireFileLock(path)
	if err == nil {
		_ = second.release()
		t.Fatal("second lock acquisition succeeded")
	}
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("second lock = %v, want ErrLocked", err)
	}
}
