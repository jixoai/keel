//go:build !windows

package deskcu

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLoadRejectsFIFOWithoutBlocking(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := LoadStoredToken()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrTokenUnreadable) {
			t.Fatalf("FIFO err = %v, want ErrTokenUnreadable", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("LoadStoredToken blocked on a FIFO")
	}
}

func TestLoadRejectsSymlinkedParent(t *testing.T) {
	pinTokenHome(t)
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	t.Setenv(EnvTokenFile, filepath.Join(link, "keel-token"))
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenUnreadable) {
		t.Fatalf("symlinked parent err = %v, want ErrTokenUnreadable", err)
	}
}
