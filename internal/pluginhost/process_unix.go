//go:build !windows

package pluginhost

import (
	"errors"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func killProcessID(pid int) error {
	if pid <= 0 {
		return errors.New("pluginhost: invalid process id")
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}
