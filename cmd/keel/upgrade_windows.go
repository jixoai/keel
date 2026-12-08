//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// MessageBox answers. x/sys exports the MB_* style flags but not these two
// return values.
const (
	idYes = 6
	idOK  = 1
)

// processAlive reports whether pid currently exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied still means the process exists; an invalid parameter
		// means there is no such pid.
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(handle)
	// A pid stays openable while any handle to the process object exists, so
	// OpenProcess alone is not liveness. STILL_ACTIVE (259) means running.
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return true
	}
	return code == 259
}

// endProcess terminates pid. Windows has no SIGTERM for a process the caller
// did not spawn (the running Keel came from an earlier download), so the only
// local stop is termination. The event ledger is crash-safe and the next start
// recovers, which is why this is the documented fallback rather than a
// graceful close.
func endProcess(pid int) error {
	if pid <= 0 {
		return errors.New("invalid process id")
	}
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("open process %d: %w", pid, err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.TerminateProcess(handle, 1); err != nil {
		return fmt.Errorf("terminate process %d: %w", pid, err)
	}
	return nil
}

// isRuntimeLockErr reports a rename failure caused by an open file. Windows
// answers ERROR_ACCESS_DENIED or ERROR_SHARING_VIOLATION when a file under the
// renamed directory is open; those are what a bounded retry rides out while a
// native client exits. A plain missing-source failure is not retried.
func platformRuntimeLockErr(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// holdersOfRuntimeDir names the processes whose image lives under dir. A
// native client and keel.exe both keep their executable inside the runtime
// directory, and Windows holds an image file open for the process lifetime, so
// the image path is exactly the evidence the failed rename complains about.
func holdersOfRuntimeDir(dir string) []runtimeDirHolder {
	clean := dir
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	var holders []runtimeDirHolder
	if err := forEachProcess(func(pid int) error {
		if pid <= 0 {
			return nil
		}
		if image := processImagePath(pid); image != "" && underDir(image, clean) {
			holders = append(holders, runtimeDirHolder{PID: pid, Path: image})
		}
		return nil
	}); err != nil {
		return nil
	}
	return holders
}

// forEachProcess walks the process table through a toolhelp snapshot.
func forEachProcess(fn func(pid int) error) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return err
	}
	for {
		if err := fn(int(entry.ProcessID)); err != nil {
			return err
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			// ERROR_NO_MORE_FILES ends the walk; anything else is a real error
			// the caller treats as "no evidence".
			return nil
		}
	}
}

// processImagePath resolves the full image path of pid, or "" when the process
// cannot be opened (a system process, a protection boundary).
func processImagePath(pid int) string {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)
	buf := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err != nil {
		return ""
	}
	if size == 0 || int(size) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// underDir reports whether path is inside dir (case-insensitively, the way
// Windows compares paths).
func underDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	path = strings.ToLower(filepath.Clean(path))
	dir = strings.ToLower(filepath.Clean(dir))
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// nativeConfirm shows the same question a native window would. Windows uses a
// message box: a GUI-subsystem binary (the installed app) has no console, and a
// double-clicked download's console closes as soon as the process exits, so a
// terminal line alone would never be read. Cancel, close and a missing window
// station are all refusals.
func nativeConfirm(title, text string, alert bool) (bool, error) {
	style := uint32(windows.MB_YESNO | windows.MB_ICONQUESTION | windows.MB_DEFBUTTON2 | windows.MB_SETFOREGROUND)
	if alert {
		style = uint32(windows.MB_OK | windows.MB_ICONERROR | windows.MB_SETFOREGROUND)
	}
	textPtr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return false, err
	}
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false, err
	}
	ret, err := windows.MessageBox(0, textPtr, titlePtr, style)
	if err != nil {
		return false, err
	}
	if alert {
		return ret == idOK, nil
	}
	return ret == idYes, nil
}
