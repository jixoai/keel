package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// oldReadyTimeout is the bound this change replaced. Tests scale the new
// budget down but must keep it strictly larger than this.
const oldReadyTimeout = 20 * time.Second

// TestLocalProductModules pins keel start's core module graph: the bundled
// product must assemble identity, placement and (since issue #146) the task
// board even without a project document. Superagent remains opt-in because it
// needs operator facts a default cannot invent.
func TestLocalProductModules(t *testing.T) {
	modules, err := localProductModules("")
	if err != nil {
		t.Fatalf("localProductModules: %v", err)
	}
	if !modules.Identity || !modules.Placement || !modules.Board.Enabled {
		t.Fatalf("local product modules = %+v, want identity, placement and board", modules)
	}
	if modules.Superagent.Enabled {
		t.Fatalf("local product enabled an opt-in module: %+v", modules)
	}
}

// TestLocalProductModulesHonorsGlobalDisable is the reviewer's P1: keel start
// must not ignore the installer's ~/.keel/config.toml. An explicit
// [modules.board] enabled = false there turns the desktop board off (the same
// document `keel serve` reads), while a missing file or a document without
// [modules] keeps the default-on graph.
func TestLocalProductModulesHonorsGlobalDisable(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")

	modules, err := localProductModules(path)
	if err != nil {
		t.Fatalf("missing global file: %v", err)
	}
	if !modules.Identity || !modules.Placement || !modules.Board.Enabled {
		t.Fatalf("missing global file modules = %+v, want the default-on graph", modules)
	}

	if err := os.WriteFile(path, []byte(`
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "local-only"

[modules.board]
enabled = false
`), 0o600); err != nil {
		t.Fatal(err)
	}
	modules, err = localProductModules(path)
	if err != nil {
		t.Fatalf("global disable: %v", err)
	}
	if modules.Board.Enabled {
		t.Fatalf("global [modules.board] enabled=false was ignored: %+v", modules)
	}
	if !modules.Identity || !modules.Placement {
		t.Fatalf("global disable dropped the desk graph: %+v", modules)
	}

	if err := os.WriteFile(path, []byte("version = 1\n[server]\nauth = \"local-only\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	modules, err = localProductModules(path)
	if err != nil {
		t.Fatalf("global without modules: %v", err)
	}
	if !modules.Board.Enabled {
		t.Fatalf("global without [modules] lost the default-on board: %+v", modules)
	}

	if err := os.WriteFile(path, []byte("version = 1\n[modules.board]\nbogus_key = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := localProductModules(path); err == nil {
		t.Fatal("invalid global document must fail start, not be silently ignored")
	}
}

// TestDefaultReadyWindows pins the production first-run budget. Reverting the
// constants (or defaultReadyWindows) to the old 20s fails here even though the
// scaled behavioral tests would still pass.
func TestDefaultReadyWindows(t *testing.T) {
	got := defaultReadyWindows()
	if got.primary != readyTimeout || got.retry != readyRetryTimeout {
		t.Fatalf("defaultReadyWindows() = %+v, want the named constants", got)
	}
	if got.primary < 90*time.Second {
		t.Fatalf("primary readiness window = %s, want at least 90s", got.primary)
	}
	if got.retry <= 0 {
		t.Fatalf("retry readiness window = %s, want a positive bounded window", got.retry)
	}
	if got.primary+got.retry <= oldReadyTimeout {
		t.Fatalf("total readiness budget = %s, must outlast the old %s", got.primary+got.retry, oldReadyTimeout)
	}
}

// staticAddr lets delayedListener report its address before it has bound.
type staticAddr string

func (a staticAddr) Network() string { return "tcp" }
func (a staticAddr) String() string  { return string(a) }

// delayedListener binds addr on the first Accept after delay. Probes made
// before that are refused, matching runServe's first-run state before its
// listener exists; afterwards the wrapped HTTP server answers.
type delayedListener struct {
	addr   string
	delay  time.Duration
	mu     sync.Mutex
	ln     net.Listener
	closed bool
}

func (l *delayedListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	needBind := l.ln == nil && !l.closed
	l.mu.Unlock()
	if needBind {
		time.Sleep(l.delay)
	}

	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	if l.ln == nil {
		ln, err := net.Listen("tcp", l.addr)
		if err != nil {
			l.mu.Unlock()
			return nil, err
		}
		l.ln = ln
	}
	ln := l.ln
	l.mu.Unlock()
	return ln.Accept()
}

func (l *delayedListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.ln != nil {
		return l.ln.Close()
	}
	return nil
}

func (l *delayedListener) Addr() net.Addr { return staticAddr(l.addr) }

// statusReadinessServer serves /v1/ready with status for every request.
func statusReadinessServer(t *testing.T, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ready" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// unreachableReadinessServer reserves an address that refuses connections for
// delay, then answers /v1/ready 200. That is the real first-run transport
// state before runServe binds its listener: no endpoint is served yet.
func unreachableReadinessServer(t *testing.T, delay time.Duration) string {
	t.Helper()
	reserve, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve readiness address: %v", err)
	}
	addr := reserve.Addr().String()
	if err := reserve.Close(); err != nil {
		t.Fatalf("release readiness address: %v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ready" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	if err := srv.Listener.Close(); err != nil {
		t.Fatalf("close httptest listener: %v", err)
	}
	srv.Listener = &delayedListener{addr: addr, delay: delay}
	srv.Start()
	t.Cleanup(srv.Close)
	return addr
}

// stallingReadinessServer holds the first request past readyProbeTimeout and
// answers later ones; this is the window where runServe has bound but not yet
// started serving, so an early probe can only time out.
func stallingReadinessServer(t *testing.T, stall time.Duration) string {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ready" {
			http.NotFound(w, r)
			return
		}
		if calls.Add(1) == 1 {
			time.Sleep(stall)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// withScaledWaiters replaces the production budget with short windows and
// records the launch/open effect. Restored by t.Cleanup.
func withScaledWaiters(t *testing.T, primary, retry time.Duration) (*atomic.Bool, *atomic.Bool) {
	t.Helper()
	oldWindows, oldLaunch, oldOpen := readyWindowsForLaunch, launchNativeClientFunc, openBrowserFunc
	t.Cleanup(func() {
		readyWindowsForLaunch = oldWindows
		launchNativeClientFunc = oldLaunch
		openBrowserFunc = oldOpen
	})
	var launched, opened atomic.Bool
	readyWindowsForLaunch = func() readyWindows {
		return readyWindows{primary: primary, retry: retry}
	}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		launched.Store(true)
		return nil, nil
	}
	openBrowserFunc = func(string) error {
		opened.Store(true)
		return nil
	}
	return &launched, &opened
}

func assertRetryNotice(t *testing.T, log string) {
	t.Helper()
	if !strings.Contains(log, "still starting") {
		t.Fatalf("retry notice missing; log:\n%s", log)
	}
	if strings.Contains(log, "still not ready") {
		t.Fatalf("reported a final failure although the server became ready; log:\n%s", log)
	}
}

// TestWaitForReadyOutlastsOldBound is a scaled first run: with the 3s test
// budget standing in for the 120s total, the old 20s cutoff lands at 500ms.
// The address refuses connections past it and then answers 200, which the old
// behavior abandoned.
func TestWaitForReadyOutlastsOldBound(t *testing.T) {
	const budget = 3 * time.Second
	const oldCutoff = budget / 6 // 20s of the 120s total
	addr := unreachableReadinessServer(t, oldCutoff+100*time.Millisecond)

	started := time.Now()
	if !waitForReady(context.Background(), addr, budget) {
		t.Fatal("waitForReady = false, want true once the listener appeared")
	}
	if elapsed := time.Since(started); elapsed < oldCutoff {
		t.Fatalf("waitForReady returned after %s, before the old-cutoff equivalent %s", elapsed, oldCutoff)
	}
}

// TestWaitForReadyProbeTimeoutThenReady pins the probe-error branch: the first
// request outlives readyProbeTimeout, is abandoned, and the next probe sees
// the ready server.
func TestWaitForReadyProbeTimeoutThenReady(t *testing.T) {
	addr := stallingReadinessServer(t, 2*readyProbeTimeout)

	started := time.Now()
	if !waitForReady(context.Background(), addr, 3*time.Second) {
		t.Fatal("waitForReady = false, want true after the first probe timed out")
	}
	if elapsed := time.Since(started); elapsed < readyProbeTimeout {
		t.Fatalf("waitForReady returned after %s, before the probe timeout %s", elapsed, readyProbeTimeout)
	}
}

// TestWaitForReadyTimeout pins the bounded failure path: a server that answers
// non-200 must return false instead of polling forever.
func TestWaitForReadyTimeout(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusServiceUnavailable)

	started := time.Now()
	if waitForReady(context.Background(), addr, 400*time.Millisecond) {
		t.Fatal("waitForReady = true, want false for a server that never becomes ready")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("waitForReady overran its timeout: %s", elapsed)
	}
}

// TestWaitForReadyCanceled proves the waiter stops with its context instead of
// polling out a long window after runServe has returned.
func TestWaitForReadyCanceled(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusServiceUnavailable)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	started := time.Now()
	if waitForReady(ctx, addr, 10*time.Second) {
		t.Fatal("waitForReady = true after cancellation")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("waitForReady kept polling for %s after cancellation", elapsed)
	}
}

// TestLaunchNativeWhenReadyUsesProductionWaiter drives the real production
// caller with scaled windows and a recording launcher. The retry notice proves
// it went through waitForReadyForLaunch rather than a direct short wait.
func TestLaunchNativeWhenReadyUsesProductionWaiter(t *testing.T) {
	addr := unreachableReadinessServer(t, 700*time.Millisecond)
	launched, _ := withScaledWaiters(t, 200*time.Millisecond, 3*time.Second)

	var stderr bytes.Buffer
	launchNativeWhenReady(context.Background(), addr, nativeClientLaunch{Path: "/nonexistent/Keel"}, &stderr)
	if !launched.Load() {
		t.Fatalf("native client was not launched; log:\n%s", stderr.String())
	}
	assertRetryNotice(t, stderr.String())
}

// TestOpenWhenReadyUsesProductionWaiter is the browser fallback counterpart:
// the same wrapper and budget gate the open effect.
func TestOpenWhenReadyUsesProductionWaiter(t *testing.T) {
	addr := unreachableReadinessServer(t, 700*time.Millisecond)
	_, opened := withScaledWaiters(t, 200*time.Millisecond, 3*time.Second)

	var stderr bytes.Buffer
	openWhenReady(context.Background(), addr, &stderr)
	if !opened.Load() {
		t.Fatalf("browser was not opened; log:\n%s", stderr.String())
	}
	assertRetryNotice(t, stderr.String())
}

// TestWaitForReadyActionableFailure proves the production wrapper's final
// message names the probe URL and the manual command after both windows.
func TestWaitForReadyActionableFailure(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusServiceUnavailable)
	withScaledWaiters(t, 150*time.Millisecond, 150*time.Millisecond)

	var stderr bytes.Buffer
	if waitForReadyForLaunch(context.Background(), addr, &stderr, "launch /tmp/Keel manually") {
		t.Fatal("waitForReadyForLaunch = true, want false for a server that never becomes ready")
	}
	log := stderr.String()
	for _, want := range []string{"still not ready", "/v1/ready", "launch /tmp/Keel manually"} {
		if !strings.Contains(log, want) {
			t.Fatalf("failure message missing %q; log:\n%s", want, log)
		}
	}
}

// TestWaitForReadyStopsOnCancelWhileWaiting covers cancellation during the
// bounded retry window, not only before the first probe.
func TestWaitForReadyStopsOnCancelWhileWaiting(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusServiceUnavailable)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	if waitForReadyWithRetry(ctx, addr, readyWindows{primary: 50 * time.Millisecond, retry: 10 * time.Second}, io.Discard, "manual") {
		t.Fatal("waitForReadyWithRetry = true after cancellation")
	}
}

// TestLaunchNativeFailureOpensBrowserFallback is issue #774's start-path
// fallback: when the native client cannot start (spawn error), the embedded
// web client is opened in the browser so the launch still shows a window.
func TestLaunchNativeFailureOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch = oldLaunch, oldOpen, oldWindows
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return nil, errors.New("spawn Keel.exe: not found")
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	native := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/missing/Keel.exe"}, &stderr)
	if native != nil {
		t.Fatalf("launch failure returned a native observation: %+v", native)
	}
	if !opened {
		t.Fatalf("native launch failure did not open the browser fallback; log:\n%s", stderr.String())
	}
	for _, want := range []string{"did not open", "in the browser"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("fallback log missing %q:\n%s", want, stderr.String())
		}
	}
}

// TestLaunchNativeSuccessNoBrowser is the positive control: a launched native
// client never opens a browser.
func TestLaunchNativeSuccessNoBrowser(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 50 * time.Millisecond
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	native := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel"}, &stderr)
	if native == nil {
		t.Fatal("a successful native launch returned nil")
	}
	if opened {
		t.Fatalf("a native window launch also opened the browser; log:\n%s", stderr.String())
	}
}

// TestLaunchNativeEarlyExitOpensBrowserFallback is the reviewer P1: a spawn
// that succeeds but whose child leaves at once with an error opened no window
// (the first-start path used to AttachNative unconditionally, which ended the
// host with neither window nor browser). The fallback opens the embedded web
// client and the launch reports no attached native.
func TestLaunchNativeEarlyExitOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 200 * time.Millisecond
	exited := make(chan struct{})
	close(exited)
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited, err: errors.New("exit status 1")}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	started := time.Now()
	native := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr)
	if native != nil {
		t.Fatalf("early-exiting native was returned for no-window handling: %+v", native)
	}
	if !opened {
		t.Fatalf("early-exiting native did not open the browser fallback; log:\n%s", stderr.String())
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("early-exit observation took %s; the settle window must be short", elapsed)
	}
	for _, want := range []string{"exited early", "exit status 1", "did not open", "in the browser"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("early-exit fallback log missing %q:\n%s", want, stderr.String())
		}
	}
}

// TestLaunchNativeCleanEarlyExitOpensBrowserFallback: even a clean exit before
// any window opened is no window — the tray client cannot leave before
// showing one, so the same fallback runs rather than leaving the host silent.
func TestLaunchNativeCleanEarlyExitOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 200 * time.Millisecond
	exited := make(chan struct{})
	close(exited)
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	native := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr)
	if native != nil {
		t.Fatalf("early-exiting native was returned: %+v", native)
	}
	if !opened {
		t.Fatalf("clean early exit did not open the browser fallback; log:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "exited before its window opened") {
		t.Fatalf("clean early exit was not reported:\n%s", stderr.String())
	}
}

// TestLaunchNativeReadyTimeoutNoDoubleWait is the reviewer P2-2: after the
// readiness budget expires the fallback used to call openWhenReady, which ran
// the entire primary+retry wait a second time (up to 120s). The timeout now
// reports once, launches nothing and opens no browser.
func TestLaunchNativeReadyTimeoutNoDoubleWait(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusServiceUnavailable)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows {
		return readyWindows{primary: 150 * time.Millisecond, retry: 150 * time.Millisecond}
	}
	nativeStartupSettle = 50 * time.Millisecond
	launched := false
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		launched = true
		return &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}, nil
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }

	var stderr bytes.Buffer
	started := time.Now()
	native := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr)
	elapsed := time.Since(started)
	if native != nil {
		t.Fatalf("readiness timeout returned a native: %+v", native)
	}
	if launched {
		t.Fatalf("native client was launched after readiness timed out; log:\n%s", stderr.String())
	}
	if opened {
		t.Fatalf("browser opened although the server never became ready; log:\n%s", stderr.String())
	}
	if elapsed > 700*time.Millisecond {
		t.Fatalf("readiness timeout took %s with a 300ms budget; the fallback waited twice:\n%s", elapsed, stderr.String())
	}
	if got := strings.Count(stderr.String(), "still not ready"); got != 1 {
		t.Fatalf("readiness timeout reported %d final failures, want 1; log:\n%s", got, stderr.String())
	}
	if !strings.Contains(stderr.String(), "launch /fake/Keel.exe manually") {
		t.Fatalf("readiness timeout lost the manual launch instruction:\n%s", stderr.String())
	}
}
