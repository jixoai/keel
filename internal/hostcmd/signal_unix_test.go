//go:build unix

package hostcmd

import "syscall"

// processAlive reports whether pid exists (signal 0 probe).
func processAlive(pid int) bool {
	return syscall.Kill(pid, syscall.Signal(0)) == nil
}
