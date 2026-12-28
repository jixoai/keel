//go:build windows

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// cdcWatchLock is a LockFileEx lock on a sidecar file next to a tenant file. A
// live watcher holds a SHARED lock; open-time orphan cleanup tries an EXCLUSIVE
// non-blocking lock, which succeeds only when no live watcher in any process
// holds the shared lock (a crashed process's lock is released by the kernel).
type cdcWatchLock struct {
	file       *os.File
	overlapped windows.Overlapped
	shared     bool
}

func openCDCLockFile(lockPath string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
}

func acquireCDCTenantWatchLock(ctx context.Context, lockPath string) (*cdcWatchLock, error) {
	file, err := openCDCLockFile(lockPath)
	if err != nil {
		return nil, err
	}
	lock := &cdcWatchLock{file: file, shared: true}
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		err := windows.LockFileEx(
			windows.Handle(file.Fd()),
			windows.LOCKFILE_FAIL_IMMEDIATELY,
			0, 1, 0, &lock.overlapped,
		)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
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

func tryAcquireCDCTenantCleanupLock(lockPath string) (*cdcWatchLock, bool, error) {
	file, err := openCDCLockFile(lockPath)
	if err != nil {
		return nil, false, err
	}
	lock := &cdcWatchLock{file: file}
	err = windows.LockFileEx(
		windows.Handle(file.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &lock.overlapped,
	)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return lock, true, nil
}

func (l *cdcWatchLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &l.overlapped)
	_ = l.file.Close()
	l.file = nil
}
