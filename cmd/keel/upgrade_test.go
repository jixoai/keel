package main

// The upgrade preflight state machine: running → confirm → stop → wait →
// install → continue. Every effect is a seam, so the real decision order runs
// in one process; the Windows-only file-lock half is modeled by a fake rename
// that answers a sharing violation until the "old process" releases it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// freeLoopbackAddr returns an address nothing listens on, so the exit wait's
// TCP probe fails immediately.
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// upgradeFixture replaces every effect the preflight drives and records the
// calls in order.
type upgradeFixture struct {
	t      *testing.T
	addr   string
	states []string

	probeReturns  instanceInfo
	probeRunning  bool
	stopCalls     int
	stopErr       error
	waitCalls     int
	waitErr       error
	confirmCalls  int
	confirmAnswer bool
	confirmErr    error
	installCalls  int
	installRoot   string
	installErr    error
	notifyCalls   int
	notifyText    []string
	terminal      bool
}

func newUpgradeFixture(t *testing.T) *upgradeFixture {
	t.Helper()
	f := &upgradeFixture{t: t, addr: freeLoopbackAddr(t), installRoot: "/fake/runtime"}
	oldProbe, oldStop, oldWait := probeInstanceFunc, stopInstanceFunc, waitInstanceExitFunc
	oldTerm, oldConfirm, oldNotify, oldInstall := terminalActiveFunc, confirmUpgradeFunc, notifyFailureFunc, installRuntimeFunc
	oldHolders := runtimeDirHolders
	t.Cleanup(func() {
		probeInstanceFunc, stopInstanceFunc, waitInstanceExitFunc = oldProbe, oldStop, oldWait
		terminalActiveFunc, confirmUpgradeFunc, notifyFailureFunc, installRuntimeFunc = oldTerm, oldConfirm, oldNotify, oldInstall
		runtimeDirHolders = oldHolders
	})
	probeInstanceFunc = func(string) (instanceInfo, bool) {
		if !f.probeRunning {
			return instanceInfo{}, false
		}
		return f.probeReturns, true
	}
	stopInstanceFunc = func(string, instanceInfo) error {
		f.stopCalls++
		return f.stopErr
	}
	waitInstanceExitFunc = func(string, instanceInfo, time.Duration) error {
		f.waitCalls++
		return f.waitErr
	}
	terminalActiveFunc = func() bool { return f.terminal }
	confirmUpgradeFunc = func(instanceInfo, string) (bool, error) {
		f.confirmCalls++
		return f.confirmAnswer, f.confirmErr
	}
	notifyFailureFunc = func(text string) { f.notifyCalls++; f.notifyText = append(f.notifyText, text) }
	installRuntimeFunc = func(io.Writer) (string, error) {
		f.installCalls++
		return f.installRoot, f.installErr
	}
	runtimeDirHolders = func(string) []runtimeDirHolder { return nil }
	return f
}

func (f *upgradeFixture) run(assumeYes, noOpen bool) (int, bool, string) {
	f.t.Helper()
	var stderr bytes.Buffer
	code, handled := handleRunningInstance(f.addr, assumeYes, noOpen, &bytes.Buffer{}, &stderr)
	f.states = strings.Split(strings.TrimSpace(stderr.String()), "\n")
	return code, handled, stderr.String()
}

// TestNoInstanceContinuesNormally pins the normal start: no probe answer means
// no preflight at all.
func TestNoInstanceContinuesNormally(t *testing.T) {
	f := newUpgradeFixture(t)
	code, handled, log := f.run(false, false)
	if code != 0 || handled {
		t.Fatalf("run = (%d, %v); want (0, false)", code, handled)
	}
	if log != "" {
		t.Fatalf("a normal start printed upgrade output: %q", log)
	}
}

// TestUpgradeRefusesWithoutConfirmationInNonInteractiveRun is the issue's
// default policy: a double-click or a scripted run without --yes must not
// replace a live runtime. It names the manual sequence.
func TestUpgradeRefusesWithoutConfirmationInNonInteractiveRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	// Make the build look like a release (embedded web) so the "runtime is
	// already installed" shortcut does not apply: no marker exists in this
	// fresh home.
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	oldTree := filepath.Join(home, "runtime", version, "web")
	writeTreeFile(t, oldTree, "<html>filler</html>")
	oldClient := filepath.Join(home, "runtime", version, "client")
	if err := os.MkdirAll(oldClient, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTreeFile(t, filepath.Join(oldClient, "Keel.exe"), "old runner")

	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}
	f.terminal = false

	code, handled, log := f.run(false, false)
	if code != 1 || !handled {
		t.Fatalf("run = (%d, %v); want (1, true)", code, handled)
	}
	if !strings.Contains(log, string(stateRunning)) {
		t.Fatalf("refusal is missing the running state:\n%s", log)
	}
	if !strings.Contains(log, "--yes") || !strings.Contains(log, "退出 Keel") {
		t.Fatalf("refusal does not name the manual sequence:\n%s", log)
	}
	if f.stopCalls != 0 || f.waitCalls != 0 || f.installCalls != 0 {
		t.Fatalf("refusal performed effects: stop=%d wait=%d install=%d", f.stopCalls, f.waitCalls, f.installCalls)
	}
	if f.notifyCalls == 0 {
		t.Fatal("refusal did not notify a window-less reader")
	}
	// The existing runtime is intact.
	if data, err := os.ReadFile(filepath.Join(oldClient, "Keel.exe")); err != nil || string(data) != "old runner" {
		t.Fatalf("refusal disturbed the runtime: %q err=%v", data, err)
	}
}

// TestUpgradeDeclinedByReaderKeepsRuntime is the interactive "no": nothing is
// stopped, installed or replaced.
func TestUpgradeDeclinedByReaderKeepsRuntime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}
	f.terminal = true
	f.confirmAnswer = false

	code, handled, log := f.run(false, false)
	if code != 0 || !handled {
		t.Fatalf("run = (%d, %v); want (0, true)", code, handled)
	}
	if f.confirmCalls != 1 {
		t.Fatalf("confirm calls = %d; want 1", f.confirmCalls)
	}
	if f.stopCalls != 0 || f.waitCalls != 0 || f.installCalls != 0 {
		t.Fatalf("decline performed effects: stop=%d wait=%d install=%d", f.stopCalls, f.waitCalls, f.installCalls)
	}
	if !strings.Contains(log, "unchanged") {
		t.Fatalf("decline does not say the runtime is unchanged:\n%s", log)
	}
}

// TestUpgradeStopsThenInstallsAndContinues is the issue's expected path: the
// confirmed stop waits for the release, installs, and hands back to the caller
// so this build starts. States appear in the documented order.
func TestUpgradeStopsThenInstallsAndContinues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}

	code, handled, log := f.run(true, true)
	if code != 0 || handled {
		t.Fatalf("run = (%d, %v); want (0, false) so the start continues", code, handled)
	}
	if f.stopCalls != 1 || f.waitCalls != 1 || f.installCalls != 1 {
		t.Fatalf("effects: stop=%d wait=%d install=%d; want one each", f.stopCalls, f.waitCalls, f.installCalls)
	}
	if f.confirmCalls != 0 {
		t.Fatalf("--yes still asked (%d prompt(s))", f.confirmCalls)
	}
	order := []string{string(stateRunning), string(stateWaitingExit), string(stateInstalling), string(stateSuccess)}
	last := -1
	for _, want := range order {
		index := strings.Index(log, want)
		if index < 0 {
			t.Fatalf("state %q missing from:\n%s", want, log)
		}
		if index < last {
			t.Fatalf("state %q appears out of order:\n%s", want, log)
		}
		last = index
	}
}

// TestUpgradeReusesMatchingRuntime pins the idempotent case: the same build's
// runtime is already installed, so a second run reports the running instance
// and installs nothing (no pointless rename, no port fight).
func TestUpgradeReusesMatchingRuntime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	// A source build has no embedded payload: runtimeReadyForPayload is true.
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: version}
	f.terminal = false
	opened := false
	oldOpen := openBrowserFunc
	t.Cleanup(func() { openBrowserFunc = oldOpen })
	openBrowserFunc = func(string) error { opened = true; return nil }
	oldLaunch := launchNativeClientFunc
	t.Cleanup(func() { launchNativeClientFunc = oldLaunch })
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) { opened = true; return nil, nil }

	code, handled, log := f.run(false, false)
	if code != 0 || !handled {
		t.Fatalf("run = (%d, %v); want (0, true)", code, handled)
	}
	if f.stopCalls != 0 || f.installCalls != 0 {
		t.Fatalf("reuse performed effects: stop=%d install=%d", f.stopCalls, f.installCalls)
	}
	if !strings.Contains(log, "nothing to install") || !strings.Contains(log, "already running") {
		t.Fatalf("reuse message is unclear:\n%s", log)
	}
	if !opened {
		t.Fatal("reuse did not open the existing instance")
	}
}

// TestUpgradeRefusesForeignInstance pins the KEEL_HOME boundary: another
// install's server is not ours to stop.
func TestUpgradeRefusesForeignInstance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0", HomeID: "/somewhere/else"}

	code, handled, log := f.run(true, true)
	if code != 1 || !handled {
		t.Fatalf("run = (%d, %v); want (1, true)", code, handled)
	}
	if f.stopCalls != 0 || f.installCalls != 0 {
		t.Fatalf("foreign refusal performed effects: stop=%d install=%d", f.stopCalls, f.installCalls)
	}
	if !strings.Contains(log, "different KEEL_HOME") {
		t.Fatalf("foreign refusal is not diagnosable:\n%s", log)
	}
}

// TestUpgradeStopRefusalIsNotEscalated pins the 401/403 boundary: a peer that
// refused this caller's credential must not be killed by the pid fallback. The
// command reports the credential and the manual path instead.
func TestUpgradeStopRefusalIsNotEscalated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	// A real stop request against a listener that answers 401 (the operator-key
	// boundary) and a pid that would otherwise be a kill target.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": 4242, "homeId": homeID(), "version": "0.10.0"})
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, `{"error":"invalid admin token"}`, http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "http://")

	info, ok := probeInstanceFunc(addr)
	if !ok {
		t.Fatal("probe did not see the fixture instance")
	}
	var ended atomic.Int32
	oldEnd := endProcessFunc
	t.Cleanup(func() { endProcessFunc = oldEnd })
	endProcessFunc = func(int) error { ended.Add(1); return nil }
	err := stopInstance(addr, info)
	if err == nil {
		t.Fatal("a refused credential was reported as a successful stop")
	}
	if ended.Load() != 0 {
		t.Fatalf("a refused credential escalated to a kill (kills=%d)", ended.Load())
	}
	for _, want := range []string{"credential", "退出 Keel"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal is not actionable (%q missing): %v", want, err)
		}
	}
}

// TestUpgradeStopTimeoutIsRetryable pins the failed-retryable state: a stop
// that never releases names the pid and the retry command, and the runtime is
// not installed over.
func TestUpgradeStopTimeoutIsRetryable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}
	f.waitErr = errors.New("the running Keel (pid 4242) did not exit within 30s")

	code, handled, log := f.run(true, true)
	if code != 1 || !handled {
		t.Fatalf("run = (%d, %v); want (1, true)", code, handled)
	}
	if f.installCalls != 0 {
		t.Fatalf("install ran after a failed stop (%d)", f.installCalls)
	}
	if !strings.Contains(log, string(stateFailedRetry)) || !strings.Contains(log, "4242") {
		t.Fatalf("timeout is not diagnosable:\n%s", log)
	}
}

// TestUpgradeInstallFailureKeepsOldTree pins the install failure state: the
// lock report is surfaced with pid/file and the retry instruction, and the old
// runtime is untouched (moveAsideDir never deletes it).
func TestUpgradeInstallFailureKeepsOldTree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}
	f.installErr = &runtimeLockedError{
		Path:   filepath.Join(home, "runtime", version, "client"),
		Target: filepath.Join(home, "runtime", version, "client.previous"),
		Err:    errors.New("Access is denied."),
		Holders: []runtimeDirHolder{{
			PID:  777,
			Path: filepath.Join(home, "runtime", version, "client", "Keel.exe"),
		}},
	}

	code, handled, log := f.run(true, true)
	if code != 1 || !handled {
		t.Fatalf("run = (%d, %v); want (1, true)", code, handled)
	}
	for _, want := range []string{"pid 777", "Keel.exe", "still in place", "`keel start` again"} {
		if !strings.Contains(log, want) {
			t.Fatalf("install failure is missing %q:\n%s", want, log)
		}
	}
	if f.notifyCalls != 1 {
		t.Fatalf("notify calls = %d; want 1", f.notifyCalls)
	}
	// The window shows the same state line the terminal printed, so one story
	// reaches both readers.
	if !strings.Contains(f.notifyText[0], string(stateFailedRetry)) {
		t.Fatalf("dialog text does not carry the state line:\n%s", f.notifyText[0])
	}
}

// TestStopCmdWithNoInstanceIsANoop pins `keel stop`'s idle answer.
func TestStopCmdWithNoInstanceIsANoop(t *testing.T) {
	f := newUpgradeFixture(t)
	var stdout, stderr bytes.Buffer
	oldProbe := probeInstanceFunc
	t.Cleanup(func() { probeInstanceFunc = oldProbe })
	probeInstanceFunc = func(string) (instanceInfo, bool) { return instanceInfo{}, false }
	code := runStopCmd([]string{"--addr", f.addr}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d; want 0", code)
	}
	if !strings.Contains(stdout.String(), "nothing to stop") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

// TestStopCmdStopsAndWaits pins the explicit stop command: the same contract
// the upgrade uses, without installing anything.
func TestStopCmdStopsAndWaits(t *testing.T) {
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0"}
	var stdout, stderr bytes.Buffer
	code := runStopCmd([]string{"--addr", f.addr}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d; want 0", code)
	}
	if f.stopCalls != 1 || f.waitCalls != 1 {
		t.Fatalf("stop=%d wait=%d; want one each", f.stopCalls, f.waitCalls)
	}
	if !strings.Contains(stdout.String(), "stopped Keel") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

// TestStopCmdRefusesForeignInstance pins the same KEEL_HOME boundary on the
// direct command.
func TestStopCmdRefusesForeignInstance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: "0.10.0", HomeID: "/elsewhere"}
	var stdout, stderr bytes.Buffer
	if code := runStopCmd([]string{"--addr", f.addr}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit = %d; want 1", code)
	}
	if f.stopCalls != 0 {
		t.Fatalf("foreign instance was stopped (%d)", f.stopCalls)
	}
}

// TestStartAcceptsYesAndNoOpen pins the flag surface the issue asks to keep
// clear: --yes and --no-open parse, and --yes drives the same state machine.
func TestStartAcceptsYesAndNoOpen(t *testing.T) {
	free := freeLoopbackAddr(t)
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: version}
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	oldDesktop, oldLaunch, oldOpen := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc
	t.Cleanup(func() { desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc = oldDesktop, oldLaunch, oldOpen })
	desktopCalled, launchCalled, openCalled := false, false, false
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		desktopCalled = true
		return &nativeClientLaunch{Path: "/fake/Keel"}
	}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		launchCalled = true
		return &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}, nil
	}
	openBrowserFunc = func(string) error { openCalled = true; return nil }

	var stdout, stderr bytes.Buffer
	code := runStartCmd([]string{"--addr", free, "--yes", "--no-open"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("--yes --no-open exit = %d; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "nothing to install") {
		t.Fatalf("reuse path did not run:\n%s", stderr.String())
	}
	if desktopCalled || launchCalled || openCalled {
		t.Fatalf("--no-open opened a surface: desktop=%v launch=%v browser=%v", desktopCalled, launchCalled, openCalled)
	}
	_ = f
}

// TestReleaseDirHoldersEndsOnlyOwnRuntimeHolders pins the guard on the one
// place the upgrade ends a process it did not start: a holder whose image is
// outside this install's runtime root, this process itself, and a holder that
// died between the snapshot and the kill are all skipped.
func TestReleaseDirHoldersEndsOnlyOwnRuntimeHolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	// A payload that is NOT installed, so releaseRuntimeDirHolders gets past its
	// early return and evaluates the holders.
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	root := filepath.Join(home, "runtime", version)

	oldHolders, oldEnd, oldAlive := runtimeDirHolders, endProcessFunc, processAliveFunc
	t.Cleanup(func() { runtimeDirHolders, endProcessFunc, processAliveFunc = oldHolders, oldEnd, oldAlive })
	runtimeDirHolders = func(string) []runtimeDirHolder {
		return []runtimeDirHolder{
			{PID: 111, Path: filepath.Join(root, "client", "Keel.exe")},         // ours: ended
			{PID: 222, Path: filepath.Join(root, "..", "other", "Keel.exe")},    // another install: skipped
			{PID: 333, Path: `/elsewhere/Keel.exe`},                             // unrelated: skipped
			{PID: os.Getpid(), Path: filepath.Join(root, "client", "Keel.exe")}, // this process: skipped
			{PID: 444, Path: filepath.Join(root, "client", "Keel.exe")},         // ours but already dead: skipped
		}
	}
	var ended []int
	endProcessFunc = func(pid int) error { ended = append(ended, pid); return nil }
	processAliveFunc = func(pid int) bool { return pid != 444 }

	releaseRuntimeDirHolders()
	if len(ended) != 1 || ended[0] != 111 {
		t.Fatalf("ended = %v; want only pid 111", ended)
	}
}

// TestRuntimeRootContainsRejectsTraversalAndSiblings pins the path test the
// guard relies on: a ../ traversal and a sibling with the same prefix are not
// inside the root.
func TestRuntimeRootContainsRejectsTraversalAndSiblings(t *testing.T) {
	// The base must be an ABSOLUTE path for the same platform the test runs on:
	// `filepath.Separator` alone is a root-relative path on Windows (no volume),
	// so IsAbs rejects it and every "inside" case would read as false. t.TempDir
	// is the portable absolute base.
	home := t.TempDir()
	root := filepath.Join(home, ".keel", "runtime", "0.11.0")
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(root, "client", "Keel.exe"), true},
		{root, true},
		{filepath.Join(root, "..", "other", "Keel.exe"), false},
		{root + "0", false},
		{filepath.Join(home, "elsewhere", "Keel.exe"), false},
		{"relative/Keel.exe", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := runtimeRootContains(root, tc.path); got != tc.want {
			t.Errorf("runtimeRootContains(%q) = %t, want %t", tc.path, got, tc.want)
		}
	}
}

// TestRuntimeRootContainsResolvesARelativeRoot pins the reason both sides are
// made absolute: a relative KEEL_HOME is still the same install as the fully
// qualified image path a platform scan reports, so the holder is still ours.
// Without the resolution the guard would silently stop ending any holder,
// leaving the runtime locked after an upgrade.
func TestRuntimeRootContainsResolvesARelativeRoot(t *testing.T) {
	home := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(home); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	relativeRoot := filepath.Join(".keel", "runtime", "0.11.0")
	absoluteImage, err := filepath.Abs(filepath.Join(relativeRoot, "client", "Keel.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if !runtimeRootContains(relativeRoot, absoluteImage) {
		t.Fatalf("a relative KEEL_HOME no longer claims its own image %q", absoluteImage)
	}
}

// TestStopFallbackRefusesNonLoopbackAddr pins the first half of the pid-kill
// guard: health's pid is the PEER's pid, so an --addr that is not loopback
// would SIGTERM a same-numbered local stranger. The fallback must refuse
// before any process is ended.
func TestStopFallbackRefusesNonLoopbackAddr(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	// A peer that answers 404 for stop (an older build) and reports this
	// install's homeId, so only the loopback rule is under test.
	info := instanceInfo{PID: os.Getpid(), HomeID: homeID(), Version: "0.10.0"}
	oldProbe, oldEnd := probeInstanceFunc, endProcessFunc
	t.Cleanup(func() { probeInstanceFunc, endProcessFunc = oldProbe, oldEnd })
	probeInstanceFunc = func(string) (instanceInfo, bool) { return info, true }
	var ended atomic.Int32
	endProcessFunc = func(int) error { ended.Add(1); return nil }

	oldRequest := requestStopFunc
	t.Cleanup(func() { requestStopFunc = oldRequest })
	requestStopFunc = func(string) error { return errStopRouteUnavailable }

	err := stopInstance("10.1.2.3:13750", info)
	if err == nil {
		t.Fatal("a non-loopback address was accepted for a pid kill")
	}
	if ended.Load() != 0 {
		t.Fatalf("a non-loopback address killed a local pid (%d)", ended.Load())
	}
	if !strings.Contains(err.Error(), "not a loopback address") {
		t.Fatalf("refusal is not actionable: %v", err)
	}
}

// TestStopFallbackRequiresTheSameHome pins the second half: a loopback peer
// that does not report this install's homeId (or omits it) cannot prove the
// TestStopFallbackRefusesAForeignHome pins the homeId rule: a peer that
// reports this install's home is ours; one that reports ANOTHER install's is
// not, and nothing is killed.
func TestStopFallbackRefusesAForeignHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	oldProbe, oldEnd, oldRequest, oldListener := probeInstanceFunc, endProcessFunc, requestStopFunc, listenerPIDFunc
	t.Cleanup(func() {
		probeInstanceFunc, endProcessFunc, requestStopFunc, listenerPIDFunc = oldProbe, oldEnd, oldRequest, oldListener
	})
	requestStopFunc = func(string) error { return errStopRouteUnavailable }
	var ended atomic.Int32
	endProcessFunc = func(int) error { ended.Add(1); return nil }
	listenerPIDFunc = func(string) (int, bool) { return 0, false }

	info := instanceInfo{PID: os.Getpid(), HomeID: "/somewhere/else", Version: "0.10.0"}
	probeInstanceFunc = func(string) (instanceInfo, bool) { return info, true }
	if err := stopInstance("127.0.0.1:13750", info); err == nil {
		t.Fatal("a foreign KEEL_HOME reached the pid fallback")
	}
	if ended.Load() != 0 {
		t.Fatalf("a foreign install's pid was killed (%d)", ended.Load())
	}
}

// TestStopFallbackPreHomeIdPeerNeedsTheListenerProof is the #74 case: a peer
// released before `homeId` existed (all 0.11.0 and earlier) reports only
// ok/pid. It must be stoppable, but only when the reported pid is PROVEN to be
// the process listening on the address. A pre-homeId peer whose pid cannot be
// proven is refused rather than guessed.
func TestStopFallbackPreHomeIdPeerNeedsTheListenerProof(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	oldProbe, oldEnd, oldRequest, oldListener := probeInstanceFunc, endProcessFunc, requestStopFunc, listenerPIDFunc
	t.Cleanup(func() {
		probeInstanceFunc, endProcessFunc, requestStopFunc, listenerPIDFunc = oldProbe, oldEnd, oldRequest, oldListener
	})
	requestStopFunc = func(string) error { return errStopRouteUnavailable }
	var ended atomic.Int32
	endProcessFunc = func(int) error { ended.Add(1); return nil }

	// A pre-homeId health body: only ok/pid/version. Version is read for the
	// message; homeId is empty by construction.
	info := instanceInfo{PID: 9215, Version: "0.10.0"}
	probeInstanceFunc = func(string) (instanceInfo, bool) { return info, true }

	// (1) The listener is a different pid -> refuse, kill nothing.
	listenerPIDFunc = func(string) (int, bool) { return 1234, true }
	ended.Store(0)
	if err := stopInstance("127.0.0.1:13794", info); err == nil {
		t.Fatal("a pre-homeId peer was killed without the listener proof")
	}
	if ended.Load() != 0 {
		t.Fatalf("an unproven pre-homeId pid was killed (%d)", ended.Load())
	}

	// (2) The platform cannot answer -> refuse, kill nothing.
	listenerPIDFunc = func(string) (int, bool) { return 0, false }
	ended.Store(0)
	if err := stopInstance("127.0.0.1:13794", info); err == nil {
		t.Fatal("a pre-homeId peer was killed when the listener could not be resolved")
	}
	if ended.Load() != 0 {
		t.Fatalf("an unprovable pid was killed (%d)", ended.Load())
	}

	// (3) The reported pid IS the listener -> the upgrade's real scenario works.
	listenerPIDFunc = func(string) (int, bool) { return info.PID, true }
	ended.Store(0)
	if err := stopInstance("127.0.0.1:13794", info); err != nil {
		t.Fatalf("a proven pre-homeId peer should be stoppable: %v", err)
	}
	if ended.Load() != 1 {
		t.Fatalf("proven pre-homeId pid ended %d processes; want 1", ended.Load())
	}
}

// TestStopFallbackAllowsALoopbackPeerOfThisHome is the positive control: only
// loopback + this install's homeId + a 404 (an older peer without the route)
// reaches the pid.
func TestStopFallbackAllowsALoopbackPeerOfThisHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	info := instanceInfo{PID: os.Getpid(), HomeID: homeID(), Version: "0.10.0"}
	oldProbe, oldEnd, oldRequest := probeInstanceFunc, endProcessFunc, requestStopFunc
	t.Cleanup(func() { probeInstanceFunc, endProcessFunc, requestStopFunc = oldProbe, oldEnd, oldRequest })
	probeInstanceFunc = func(string) (instanceInfo, bool) { return info, true }
	requestStopFunc = func(string) error { return errStopRouteUnavailable }
	var ended atomic.Int32
	endProcessFunc = func(int) error { ended.Add(1); return nil }

	if err := stopInstance("127.0.0.1:13750", info); err != nil {
		t.Fatalf("loopback + same home + no route should fall back to the pid: %v", err)
	}
	if ended.Load() != 1 {
		t.Fatalf("pid fallback ended %d processes; want 1", ended.Load())
	}
}

// TestStop503IsNotAnOlderPeer pins the mis-mapping the review found: 503 comes
// from requireAdmin ("KEEL_ADMIN_KEY is not set") on a serve/daemon, NOT from
// a missing route, so it must not be treated as permission to kill a pid. An
// old peer without the route answers 404 through the access gate.
func TestStop503IsNotAnOlderPeer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"admin api is disabled: KEEL_ADMIN_KEY is not set"}`, http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	err := requestStop(strings.TrimPrefix(srv.URL, "http://"))
	if errors.Is(err, errStopRouteUnavailable) {
		t.Fatal("503 was treated as a missing stop route; the pid fallback would then kill an unproven process")
	}
	if err == nil {
		t.Fatal("503 was reported as a successful stop")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Fatalf("503 failure is not diagnosable: %v", err)
	}
}

// TestStop404IsAnOlderPeer is the positive control for the route fact: an
// older peer's access gate answers 404, which is what the pid fallback is for.
func TestStop404IsAnOlderPeer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"route not found"}`, http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	if err := requestStop(strings.TrimPrefix(srv.URL, "http://")); !errors.Is(err, errStopRouteUnavailable) {
		t.Fatalf("404 = %v; want errStopRouteUnavailable so the pid fallback runs", err)
	}
}

// TestLoopbackAddrMatchesBrowserURL pins that the address guard accepts exactly
// the addresses browserURL treats as local: a literal loopback IP, localhost,
// and a wildcard bind (which browserURL maps to 127.0.0.1). Anything else is
// refused, because health's pid would then be on another host.
func TestLoopbackAddrMatchesBrowserURL(t *testing.T) {
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:13750", true},
		{"127.0.0.2:13750", true},
		{"[::1]:13750", true},
		{"localhost:13750", true},
		{"0.0.0.0:13750", true},
		{"[::]:13750", true},
		{":13750", true},
		{"10.1.2.3:13750", false},
		{"example.com:13750", false},
		{"192.168.1.10:13750", false},
		{"13750", false},
	} {
		if got := loopbackAddr(tc.addr); got != tc.want {
			t.Errorf("loopbackAddr(%q) = %t, want %t", tc.addr, got, tc.want)
		}
	}
}

// TestUpgradeDrainingInstanceWaitsThenStartsFresh is issue #774's relaunch
// right after 退出 Keel: the old host is still in its ordered drain and
// answers /v1/health with draining=true. Reusing it would launch a second
// client that forwards to the dying instance and exits, leaving no window.
// The preflight waits for the exit and then lets the normal first start run.
func TestUpgradeDrainingInstanceWaitsThenStartsFresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: version, HomeID: homeID(), Draining: true}
	f.terminal = false

	code, handled, log := f.run(false, false)
	if code != 0 || handled {
		t.Fatalf("run = (%d, %v); want (0, false) so the fresh start continues", code, handled)
	}
	if f.waitCalls != 1 {
		t.Fatalf("waitInstanceExit calls = %d; want 1 waiting out the drain", f.waitCalls)
	}
	if f.stopCalls != 0 || f.installCalls != 0 {
		t.Fatalf("draining wait performed effects: stop=%d install=%d", f.stopCalls, f.installCalls)
	}
	for _, want := range []string{"shutting down", "waiting for it to exit", "starting a fresh instance"} {
		if !strings.Contains(log, want) {
			t.Fatalf("draining wait log missing %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "nothing to install") {
		t.Fatalf("a draining host was reported as reusable:\n%s", log)
	}
}

// TestUpgradeDrainingInstanceWaitFailureStops is the failure half: a drain
// that never releases the port reports the retryable failure instead of
// starting a second host against the same address.
func TestUpgradeDrainingInstanceWaitFailureStops(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	f := newUpgradeFixture(t)
	f.probeRunning = true
	f.probeReturns = instanceInfo{PID: 4242, Version: version, HomeID: homeID(), Draining: true}
	f.waitErr = errors.New("the running Keel (pid 4242) did not exit within 30s")

	code, handled, log := f.run(false, false)
	if code != 1 || !handled {
		t.Fatalf("run = (%d, %v); want (1, true)", code, handled)
	}
	if !strings.Contains(log, string(stateFailedRetry)) || !strings.Contains(log, "4242") {
		t.Fatalf("drain wait failure is not diagnosable:\n%s", log)
	}
	if f.notifyCalls == 0 {
		t.Fatal("a window-less reader was not told the drain never finished")
	}
	if f.installCalls != 0 || f.stopCalls != 0 {
		t.Fatalf("failed drain wait performed effects: stop=%d install=%d", f.stopCalls, f.installCalls)
	}
}

// TestProbeInstanceReadsDraining pins the wire contract: /v1/health's
// draining flag reaches instanceInfo, and an older peer that omits it is
// still a running instance (false).
func TestProbeInstanceReadsDraining(t *testing.T) {
	for _, tc := range []struct {
		name string
		body map[string]any
		want bool
	}{
		{"draining", map[string]any{"ok": true, "pid": 11, "homeId": "/h", "version": "0.41.0", "draining": true}, true},
		{"healthy", map[string]any{"ok": true, "pid": 12, "homeId": "/h", "version": "0.41.0"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/health" {
					http.NotFound(w, r)
					return
				}
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			t.Cleanup(srv.Close)
			info, ok := probeInstance(strings.TrimPrefix(srv.URL, "http://"))
			if !ok {
				t.Fatal("probe did not see the health fixture")
			}
			if info.Draining != tc.want {
				t.Fatalf("Draining = %v; want %v", info.Draining, tc.want)
			}
		})
	}
}

// TestOpenExistingInstanceFallsBackToBrowserWhenLaunchFails pins issue #774's
// fallback consequence: when the reuse path cannot start the native client,
// the embedded web client is opened in the browser instead of leaving the
// relaunch silent.
func TestOpenExistingInstanceFallsBackToBrowserWhenLaunchFails(t *testing.T) {
	f := newUpgradeFixture(t)
	oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle
	t.Cleanup(func() {
		desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle = oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle
	})
	nativeStartupSettle = 200 * time.Millisecond
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		return &nativeClientLaunch{Path: "/fake/Keel.exe"}
	}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return nil, errors.New("spawn Keel.exe: access denied")
	}
	opened := ""
	openBrowserFunc = func(url string) error { opened = url; return nil }

	var stderr bytes.Buffer
	openExistingInstance(f.addr, &stderr)
	if opened == "" {
		t.Fatalf("native launch failure did not fall back to the browser; log:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "access denied") {
		t.Fatalf("launch failure was not reported:\n%s", stderr.String())
	}
}

// TestOpenExistingInstanceFallsBackWhenClientExitsEarly: the launcher returned
// a child that left at once with an error (no window opened). The reuse path
// falls back to the browser instead of returning silently.
func TestOpenExistingInstanceFallsBackWhenClientExitsEarly(t *testing.T) {
	f := newUpgradeFixture(t)
	oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle
	t.Cleanup(func() {
		desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle = oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle
	})
	nativeStartupSettle = 200 * time.Millisecond
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		return &nativeClientLaunch{Path: "/fake/Keel.exe"}
	}
	exited := make(chan struct{})
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		close(exited)
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited, err: errors.New("exit status 1")}, nil
	}
	opened := ""
	openBrowserFunc = func(url string) error { opened = url; return nil }

	var stderr bytes.Buffer
	openExistingInstance(f.addr, &stderr)
	if opened == "" {
		t.Fatalf("early-exiting native client did not fall back to the browser; log:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "exited early") || !strings.Contains(stderr.String(), "exit status 1") {
		t.Fatalf("early exit was not reported:\n%s", stderr.String())
	}
}

// TestOpenExistingInstanceKeepsRunningClient is the positive control: a native
// client that keeps running (the normal window) opens no browser.
func TestOpenExistingInstanceKeepsRunningClient(t *testing.T) {
	f := newUpgradeFixture(t)
	oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle
	t.Cleanup(func() {
		desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle = oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle
	})
	nativeStartupSettle = 200 * time.Millisecond
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		return &nativeClientLaunch{Path: "/fake/Keel.exe"}
	}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	openExistingInstance(f.addr, &stderr)
	if opened {
		t.Fatalf("a running native window opened a browser too:\n%s", stderr.String())
	}
	if strings.Contains(stderr.String(), "exited early") {
		t.Fatalf("running client reported as exited:\n%s", stderr.String())
	}
}

// TestOpenExistingInstanceFallsBackWhenClientExitsAfterOldWindow proves the
// reuse path's settle window is the shared startup window, not the old 50ms
// observation: a child that fails 120ms after the spawn (a WebView init
// failure, a missing payload file checked after start) is still caught and
// falls back to the browser.
func TestOpenExistingInstanceFallsBackWhenClientExitsAfterOldWindow(t *testing.T) {
	f := newUpgradeFixture(t)
	oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle
	t.Cleanup(func() {
		desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle = oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle
	})
	nativeStartupSettle = 500 * time.Millisecond
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		return &nativeClientLaunch{Path: "/fake/Keel.exe"}
	}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		exited := make(chan struct{})
		go func() {
			time.Sleep(120 * time.Millisecond)
			close(exited)
		}()
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited, err: errors.New("exit status 1")}, nil
	}
	opened := ""
	openBrowserFunc = func(url string) error { opened = url; return nil }

	var stderr bytes.Buffer
	openExistingInstance(f.addr, &stderr)
	if opened == "" {
		t.Fatalf("a client that failed after the old 50ms window did not fall back; log:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "exited early") {
		t.Fatalf("late early-exit was not reported:\n%s", stderr.String())
	}
}

// TestOpenExistingInstanceCleanExitNoBrowser is reviewer P1: on the reuse path
// a native client exiting 0 within the settle window is the single-instance
// forward to the existing window that succeeded, NOT a failed launch. Opening
// a browser for it would pop a browser on every Keel.lnk press while a healthy
// instance runs. Only a spawn error or an error exit falls back.
func TestOpenExistingInstanceCleanExitNoBrowser(t *testing.T) {
	f := newUpgradeFixture(t)
	oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle := desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle
	t.Cleanup(func() {
		desktopLaunchFunc, launchNativeClientFunc, openBrowserFunc, nativeStartupSettle = oldLaunchDesktop, oldLaunchNative, oldOpen, oldSettle
	})
	nativeStartupSettle = 200 * time.Millisecond
	desktopLaunchFunc = func(string, string) *nativeClientLaunch {
		return &nativeClientLaunch{Path: "/fake/Keel.exe"}
	}
	exited := make(chan struct{})
	close(exited)
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	openExistingInstance(f.addr, &stderr)
	if opened {
		t.Fatalf("a clean exit (single-instance forward) opened the browser; log:\n%s", stderr.String())
	}
	if strings.Contains(stderr.String(), "exited early") || strings.Contains(stderr.String(), "before its window opened") {
		t.Fatalf("a clean exit was reported as a failure; log:\n%s", stderr.String())
	}
}
