//go:build windows

package pluginhost

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied still means the process exists; an invalid parameter
		// means there is no such PID.
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(handle)
	// A PID stays openable while any handle to the process object exists, so
	// OpenProcess alone is not liveness. Query the exit code: STILL_ACTIVE
	// (259) means running; any other code is a terminated process whose PID
	// has not been recycled yet.
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return true
	}
	return code == 259
}

func killProcessID(pid int) error {
	if pid <= 0 {
		return errors.New("pluginhost: invalid process id")
	}
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("pluginhost: open process %d: %w", pid, err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.TerminateProcess(handle, 1); err != nil {
		return fmt.Errorf("pluginhost: terminate process %d: %w", pid, err)
	}
	return nil
}
