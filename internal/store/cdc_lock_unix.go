//go:build !windows

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// cdcWatchLock is an advisory flock on a sidecar lock file next to a tenant
// file. A live watcher holds a SHARED lock; open-time orphan cleanup tries an
// EXCLUSIVE non-blocking lock, which succeeds only when no live watcher in any
// process holds the shared lock (a crashed process's locks are released by the
// kernel). The lock file itself is never removed: deleting it would let a
// second process create a new inode and bypass the lock.
type cdcWatchLock struct {
	file *os.File
}

func openCDCLockFile(lockPath string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
}

// acquireCDCTenantWatchLock takes a blocking SHARED lock for a live watcher.
// If another process is running open-time cleanup (exclusive), this waits for
// the short Unwatch transaction to finish, then the watcher installs its
// triggers as usual.
func acquireCDCTenantWatchLock(ctx context.Context, lockPath string) (*cdcWatchLock, error) {
	file, err := openCDCLockFile(lockPath)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if err == nil {
			return &cdcWatchLock{file: file}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// tryAcquireCDCTenantCleanupLock takes an EXCLUSIVE non-blocking lock. ok=false
// means a live watcher (another process, or the same process) holds the shared
// lock and the watch must not be removed.
func tryAcquireCDCTenantCleanupLock(lockPath string) (*cdcWatchLock, bool, error) {
	file, err := openCDCLockFile(lockPath)
	if err != nil {
		return nil, false, err
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &cdcWatchLock{file: file}, true, nil
}

func (l *cdcWatchLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}

var _ = unix.LOCK_SH
