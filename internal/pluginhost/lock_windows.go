//go:build windows

package pluginhost

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// fileLock is an exclusive LockFileEx lock on the plugin state-directory lock
// file. The file itself is never removed: deleting it would let a second
// process create a new inode and bypass the lock.
type fileLock struct {
	mu         sync.Mutex
	file       *os.File
	path       string
	overlapped windows.Overlapped
}

func acquireFileLock(path string) (*fileLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: open lock file %s: %w", path, err)
	}
	lock := &fileLock{file: file, path: path}
	err = windows.LockFileEx(
		windows.Handle(file.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &lock.overlapped,
	)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, path)
		}
		return nil, fmt.Errorf("pluginhost: lock %s: %w", path, err)
	}
	return lock, nil
}

func (l *fileLock) release() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	file := l.file
	l.file = nil
	l.mu.Unlock()
	if file == nil {
		return nil
	}
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &l.overlapped)
	return file.Close()
}

// verify proves this lock still owns the path. A replaced/removed lock file
// means destructive cleanup must be refused.
func (l *fileLock) verify() error {
	if l == nil {
		return ErrOwnershipLost
	}
	l.mu.Lock()
	file := l.file
	l.mu.Unlock()
	if file == nil {
		return ErrOwnershipLost
	}
	current, err := os.Stat(l.path)
	if err != nil {
		return fmt.Errorf("%w: lock file %s: %v", ErrOwnershipLost, l.path, err)
	}
	owned, err := file.Stat()
	if err != nil {
		return fmt.Errorf("%w: stat lock file %s: %v", ErrOwnershipLost, l.path, err)
	}
	if !os.SameFile(current, owned) {
		return fmt.Errorf("%w: lock file %s was replaced", ErrOwnershipLost, l.path)
	}
	return nil
}
