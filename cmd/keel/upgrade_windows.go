//go:build windows

package main

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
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

// Windows TCP table access. x/sys/windows exposes neither GetExtendedTcpTable
// nor the table constants, so the one call this file needs is bound lazily to
// iphlpapi.dll and the documented ABI numbers are pinned here.
var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	// TCP_TABLE_OWNER_PID_LISTENER reads only listening rows.
	tcpTableOwnerPIDListener = 3
	afInet                   = 2  // AF_INET
	afInet6                  = 23 // AF_INET6
	noError                  = 0
	errorInsufficientBuffer  = 122 // ERROR_INSUFFICIENT_BUFFER
)

// mibTCPRowOwnerPID is one row of the IPv4 owner-pid table (documented layout).
type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

// mibTCP6RowOwnerPID is one row of the IPv6 owner-pid table (documented layout).
type mibTCP6RowOwnerPID struct {
	LocalAddr   [16]byte
	LocalScope  uint32
	LocalPort   uint32
	RemoteAddr  [16]byte
	RemoteScope uint32
	RemotePort  uint32
	State       uint32
	OwningPID   uint32
}

// listenerPID resolves the pid of the process listening on addr from the OS's
// own listener table. This is the proof a pre-homeId peer needs: the pid health
// reported must be the process owning the listening socket, so a recycled
// number or an unrelated process cannot be hit. IPv4 is tried first, then
// IPv6; any failure to read the table is "not provable", never a guess.
func listenerPID(addr string) (int, bool) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	portNum, convErr := strconv.ParseUint(port, 10, 16)
	if convErr != nil {
		return 0, false
	}
	if pid, ok := tcpListenerPID(uint16(portNum), afInet); ok {
		return pid, true
	}
	return tcpListenerPID(uint16(portNum), afInet6)
}

// tcpListenerPID reads one address family's owner-pid listener table and
// returns the pid whose local port matches. The ABI reports the port in
// network byte order, so it is swapped before comparing.
func tcpListenerPID(port uint16, family uint32) (int, bool) {
	var size uint32
	// The first call is expected to fail with ERROR_INSUFFICIENT_BUFFER and
	// report the required size. A table with no rows at all can answer
	// otherwise, in which case there is nothing to match.
	code, _ := getExtendedTcpTable(nil, &size, false, family, tcpTableOwnerPIDListener)
	if code == noError && size == 0 {
		return 0, false
	}
	if code != errorInsufficientBuffer || size == 0 {
		return 0, false
	}
	if size < 4 {
		// Smaller than the row count header: a malformed table, not a match.
		return 0, false
	}
	buf := make([]byte, size)
	if code, _ := getExtendedTcpTable(unsafe.Pointer(&buf[0]), &size, false, family, tcpTableOwnerPIDListener); code != noError {
		return 0, false
	}
	if uintptr(size) < uintptr(len(buf)) {
		buf = buf[:size]
	}
	if len(buf) < 4 {
		return 0, false
	}
	count := *(*uint32)(unsafe.Pointer(&buf[0]))
	var rowSize uintptr
	if family == afInet {
		rowSize = unsafe.Sizeof(mibTCPRowOwnerPID{})
	} else {
		rowSize = unsafe.Sizeof(mibTCP6RowOwnerPID{})
	}
	for i := uint32(0); i < count; i++ {
		offset := 4 + uintptr(i)*rowSize
		if offset+rowSize > uintptr(len(buf)) {
			return 0, false
		}
		var owningPID uint32
		var localPort uint16
		if family == afInet {
			row := (*mibTCPRowOwnerPID)(unsafe.Pointer(&buf[offset]))
			owningPID = row.OwningPID
			low := uint16(row.LocalPort & 0xffff)
			localPort = low>>8&0xff | (low&0xff)<<8
		} else {
			row := (*mibTCP6RowOwnerPID)(unsafe.Pointer(&buf[offset]))
			owningPID = row.OwningPID
			low := uint16(row.LocalPort & 0xffff)
			localPort = low>>8&0xff | (low&0xff)<<8
		}
		if localPort == port && owningPID > 0 {
			return int(owningPID), true
		}
	}
	return 0, false
}

// getExtendedTcpTable binds the one iphlpapi call this file needs.
func getExtendedTcpTable(table unsafe.Pointer, size *uint32, order bool, family uint32, class int32) (uint32, error) {
	ordered := uintptr(0)
	if order {
		ordered = 1
	}
	r1, _, _ := procGetExtendedTcpTable.Call(
		uintptr(table),
		uintptr(unsafe.Pointer(size)),
		ordered,
		uintptr(family),
		uintptr(class),
		0,
	)
	return uint32(r1), nil
}
