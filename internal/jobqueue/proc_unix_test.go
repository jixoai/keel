//go:build unix

package jobqueue

import (
	"fmt"
	"syscall"
)

func fmtSscan(value string, out *int) (int, error) { return fmt.Sscan(value, out) }

func hostProcAlive(pid int) bool { return syscall.Kill(pid, syscall.Signal(0)) == nil }
