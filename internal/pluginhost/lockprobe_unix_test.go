//go:build !windows

package pluginhost_test

import (
	"os"
	"syscall"
)

// inheritedLockFD scans this process's descriptors for the lock file inode.
// It detects a supervisor lock fd leaked into the plugin child.
func inheritedLockFD(lockPath string) bool {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false
	}
	lockStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	for fd := 0; fd < 1024; fd++ {
		var stat syscall.Stat_t
		if err := syscall.Fstat(fd, &stat); err != nil {
			continue
		}
		if stat.Dev == lockStat.Dev && stat.Ino == lockStat.Ino {
			return true
		}
	}
	return false
}
