//go:build !windows

package pluginhost

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// fileLock is an advisory exclusive lock on the plugin state-directory lock
// file. The file itself is never removed: deleting it would let a second
// process create a new inode and bypass the lock.
type fileLock struct {
	mu   sync.Mutex
	file *os.File
	path string
}

func acquireFileLock(path string) (*fileLock, error) {
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: open lock file %s: %w", path, err)
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("pluginhost: open lock file %s: invalid file", path)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, path)
		}
		return nil, fmt.Errorf("pluginhost: lock %s: %w", path, err)
	}
	return &fileLock{file: file, path: path}, nil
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
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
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
