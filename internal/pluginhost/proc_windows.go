//go:build windows

package pluginhost

import "os/exec"

// Windows has no process group equivalent here; Stop kills the direct child.
// A daemon that needs job-object containment must add it explicitly.
func configureCommand(*exec.Cmd) {}

func terminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
