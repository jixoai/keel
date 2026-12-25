//go:build !windows

package main

import (
	"errors"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// processAlive reports whether pid currently exists. Signal 0 is a
// permission-preserving liveness probe; EPERM still means the process exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// endProcess asks a process to exit. SIGTERM is the graceful path every Keel
// serve already handles (it drains and closes); a process that ignores it
// keeps running until the caller's wait times out, which is reported rather
// than escalated silently.
func endProcess(pid int) error {
	if pid <= 0 {
		return errors.New("invalid process id")
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

// isRuntimeLockErr reports a rename failure caused by an open file. Unix
// renames never fail for that reason, so this is false: the rename either
// works or fails for a path/permission problem retrying will not fix.
func platformRuntimeLockErr(error) bool {
	return false
}

// holdersOfRuntimeDir reports the processes that hold files under dir. Unix
// has no cheap, portable mapping from an open file to its process, and the
// rename cannot be blocked this way, so no holders are reported.
func holdersOfRuntimeDir(string) []runtimeDirHolder {
	return nil
}

// nativeConfirm shows a confirmation on a host without a terminal. macOS has
// a scriptable system dialog, which is the same question the terminal would
// ask; other Unix hosts have no portable one, so the caller refuses instead of
// guessing (false, nil means "not answered").
func nativeConfirm(title, text string, alert bool) (bool, error) {
	if runtime.GOOS != "darwin" {
		return false, nil
	}
	say := func(s string) string { return strings.ReplaceAll(s, `"`, `\"`) }
	button := "Stop and install"
	icon := "note"
	if alert {
		button = "OK"
		icon = "stop"
	}
	out, err := exec.Command("osascript", "-e",
		`display dialog "`+say(text)+`" with title "`+say(title)+`" buttons {"Cancel", "`+button+`"} default button 1 with icon `+icon+` giving up after 600`).Output()
	if err != nil {
		// Cancel (or a headless session) is a refusal, never an implicit yes.
		return false, nil
	}
	return strings.Contains(string(out), "button returned: "+button), nil
}

// listenerPID resolves the pid of the process listening on addr. Unix has no
// portable in-process API for this, so it asks lsof, which ships with macOS and
// most Linux distributions. When lsof is missing, unsupported, or does not
// attribute the port to exactly one process, the answer is "not provable": the
// caller then refuses to end a process it cannot attribute, instead of guessing.
func listenerPID(addr string) (int, bool) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	// lsof wants the port only; -i lists every family and the requested port.
	out, err := exec.Command("lsof", "-nP", "-i", ":"+port, "-sTCP:LISTEN", "-t").Output()
	if err != nil {
		return 0, false
	}
	// A dual-stack listener (or one socket bound on both families) reports the
	// SAME pid more than once, so the pids are deduplicated before counting:
	// one pid repeated is an unambiguous answer, two different pids is not.
	seen := make(map[int]struct{}, 2)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pid, convErr := strconv.Atoi(strings.TrimSpace(line))
		if convErr != nil || pid <= 0 {
			continue
		}
		seen[pid] = struct{}{}
	}
	if len(seen) != 1 {
		// Zero listeners or two distinct owners: report "not provable" rather
		// than guess.
		return 0, false
	}
	for pid := range seen {
		return pid, true
	}
	return 0, false
}
