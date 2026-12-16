//go:build !unix

package sandbox

import "os/exec"

// configureProcessGroup leaves the platform's default CommandContext cancel
// behavior on platforms without Unix process groups. Host commands are refused
// on Windows/js by the catalog before this code runs.
func configureProcessGroup(cmd *exec.Cmd) {
	_ = cmd
}
