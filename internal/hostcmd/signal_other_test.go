//go:build !unix

package hostcmd

// processAlive is never exercised on an unsupported platform: the cancellation
// test is skipped by requireSupported before it runs.
func processAlive(pid int) bool { return true }
