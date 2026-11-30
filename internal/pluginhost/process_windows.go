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
	_ = windows.CloseHandle(handle)
	return true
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
