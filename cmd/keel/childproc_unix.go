//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// prepareChildProcess puts the child in its own process group so a stop can
// signal the whole tree exactly once.
func prepareChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateChild asks the child's process group to drain.
func terminateChild(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

// forceKillChild kills the process group after the drain budget.
func forceKillChild(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
