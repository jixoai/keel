//go:build !unix

package jobqueue

import "fmt"

func fmtSscan(value string, out *int) (int, error) { return fmt.Sscan(value, out) }

func hostProcAlive(pid int) bool { return true }
