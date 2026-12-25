//go:build !windows

package pluginhost

import (
	"errors"
	"os/exec"
	"syscall"
)

// configureCommand puts the plugin in its own process group so Stop can kill
// descendants it spawned, not just the direct child.
func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err == nil || errors.Is(err, syscall.ESRCH) {
			return nil
		}
	}
	return cmd.Process.Kill()
}
