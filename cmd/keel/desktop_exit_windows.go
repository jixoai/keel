//go:build windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsDesktopTree is one Job Object per desktop launch.
//
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE is the invariant this exists for: closing
// the last job handle (the host exiting, for any reason) terminates every
// process still in the job, including WebView2 children the host never saw.
// Only the native client subtree joins; the host and its detached self-update
// helper stay outside, because the helper must outlive the host (change #74).
type windowsDesktopTree struct {
	handle windows.Handle
}

func platformDesktopTree() (desktopTree, error) {
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		handle,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("set job limits: %w", err)
	}
	return &windowsDesktopTree{handle: handle}, nil
}

// assign puts the launched client (and everything it creates later) in the
// job. It runs immediately after Start, so the only gap is between process
// creation and assignment; WebView2 helpers are created later by the client
// itself.
func (t *windowsDesktopTree) assign(cmd *exec.Cmd) error {
	if t == nil || t.handle == 0 {
		return errors.New("desktop job is not open")
	}
	if cmd == nil || cmd.Process == nil {
		return errors.New("no process to assign")
	}
	handle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return fmt.Errorf("open client process %d: %w", cmd.Process.Pid, err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(t.handle, handle); err != nil {
		return fmt.Errorf("assign client process %d to job: %w", cmd.Process.Pid, err)
	}
	return nil
}

// terminate ends every process still in the job. It is the timeout/force path,
// not the normal one: a clean exit closes the handle instead.
func (t *windowsDesktopTree) terminate() {
	if t == nil || t.handle == 0 {
		return
	}
	_ = windows.TerminateJobObject(t.handle, 1)
}

// close releases the handle. With KILL_ON_JOB_CLOSE this also terminates every
// remaining member.
func (t *windowsDesktopTree) close() {
	if t == nil || t.handle == 0 {
		return
	}
	_ = windows.CloseHandle(t.handle)
	t.handle = 0
}
