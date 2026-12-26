//go:build unix

package hostcmd

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcessGroup runs the host command in its own process group and
// kills that whole group on cancellation, so a shell script's children do not
// outlive the session as orphans (mirrors internal/sandbox/hostproc_unix.go).
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
}
