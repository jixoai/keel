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

// TestLaunchNativeUsesProductionWaiter drives the real production caller with
// scaled windows and a recording launcher. The retry notice proves it went
// through waitForReadyForLaunch rather than a direct short wait.
func TestLaunchNativeUsesProductionWaiter(t *testing.T) {
	addr := unreachableReadinessServer(t, 700*time.Millisecond)
	launched, _ := withScaledWaiters(t, 200*time.Millisecond, 3*time.Second)

	var stderr bytes.Buffer
	if !launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/nonexistent/Keel"}, &stderr, nil, nil) {
		t.Fatalf("native client was not launched; log:\n%s", stderr.String())
	}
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

// waitForCondition polls a test condition until it holds or the deadline
// passes, so the async startup settle can be observed without sleeping a fixed
// duration that could flake on a slow runner.
func waitForCondition(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", timeout, what)
}

// TestLaunchNativeFailureOpensBrowserFallback is issue #774's start-path
// fallback: when the native client cannot start (spawn error), the embedded
// web client is opened in the browser so the launch still shows a window.
func TestLaunchNativeFailureOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 50 * time.Millisecond
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return nil, errors.New("spawn Keel.exe: not found")
	}
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }
	attached := false
	attach := func(*desktopNative) { attached = true }

	var stderr bytes.Buffer
	ok := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/missing/Keel.exe"}, &stderr, attach, nil)
	if ok {
		t.Fatal("a spawn failure reported a launched native window")
	}
	if attached {
		t.Fatal("a spawn failure attached a native observation")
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
// client never opens a browser and is attached only after surviving settle.
func TestLaunchNativeSuccessNoBrowser(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 80 * time.Millisecond
	child := &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) { return child, nil }
	opened := false
	openBrowserFunc = func(string) error { opened = true; return nil }
	attached := make(chan *desktopNative, 1)
	attach := func(native *desktopNative) { attached <- native }

	var stderr bytes.Buffer
	ok := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel"}, &stderr, attach, nil)
	if !ok {
		t.Fatal("a successful native launch reported no window")
	}
	select {
	case got := <-attached:
		if got != child {
			t.Fatalf("attached %+v, want the launched child", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a running native client was not attached after settle")
	}
	if opened {
		t.Fatalf("a native window launch also opened the browser; log:\n%s", stderr.String())
	}
}

// TestLaunchNativeStartDoesNotBlockOnSettle is reviewer P2: the first-start
// launch must not hold the launch path for the 2s settle window. The returned
// bool is immediate; attach arrives only after the (scaled) settle passes.
func TestLaunchNativeStartDoesNotBlockOnSettle(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 400 * time.Millisecond
	child := &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) { return child, nil }
	openBrowserFunc = func(string) error { return nil }
	attached := make(chan *desktopNative, 1)

	var stderr bytes.Buffer
	started := time.Now()
	if !launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel"}, &stderr, func(n *desktopNative) { attached <- n }, nil) {
		t.Fatal("spawn did not report a launched client")
	}
	if elapsed := time.Since(started); elapsed > 150*time.Millisecond {
		t.Fatalf("launch path blocked %s on the 400ms settle window", elapsed)
	}
	select {
	case <-attached:
		t.Fatalf("native attached %s after launch, before the 400ms settle elapsed", time.Since(started))
	case <-time.After(150 * time.Millisecond):
	}
	select {
	case got := <-attached:
		if got != child {
			t.Fatalf("attached %+v, want the launched child", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("native was never attached after settle")
	}
	if elapsed := time.Since(started); elapsed < 350*time.Millisecond {
		t.Fatalf("attach arrived after %s, before settle", elapsed)
	}
}

// TestLaunchNativeEarlyExitOpensBrowserFallback is reviewer P1: a spawn that
// succeeds but whose child leaves at once with an error opened no window. The
// first-start path must not attach that child (AttachNative would end the host
// with neither window nor browser) and opens the embedded web client instead.
func TestLaunchNativeEarlyExitOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 120 * time.Millisecond
	exited := make(chan struct{})
	close(exited)
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited, err: errors.New("exit status 1")}, nil
	}
	opened := make(chan struct{}, 1)
	openBrowserFunc = func(string) error { opened <- struct{}{}; return nil }
	attached := false
	attach := func(*desktopNative) { attached = true }

	finished := make(chan struct{})
	var stderr bytes.Buffer
	if !launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr, attach, func() { close(finished) }) {
		t.Fatal("a spawned client was reported as not launched")
	}
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatalf("early-exiting native did not open the browser fallback; log:\n%s", stderr.String())
	}
	waitForCondition(t, time.Second, "early-exit log", func() bool {
		return strings.Contains(stderr.String(), "exited early")
	})
	waitForCondition(t, time.Second, "launch finished", func() bool {
		select {
		case <-finished:
			return true
		default:
			return false
		}
	})
	if attached {
		t.Fatal("an early-exiting native was attached; AttachNative would end the host with no window")
	}
	for _, want := range []string{"exited early", "exit status 1", "did not open", "in the browser"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("early-exit fallback log missing %q:\n%s", want, stderr.String())
		}
	}
}

// TestLaunchNativeCleanEarlyExitOpensBrowserFallback: on the FIRST-START path
// even a clean exit before any window is no window (this host opened the only
// window it had), so the same fallback runs. The reuse path treats a clean
// exit differently: its clean exit is a successful single-instance forward.
func TestLaunchNativeCleanEarlyExitOpensBrowserFallback(t *testing.T) {
	addr := statusReadinessServer(t, http.StatusOK)
	oldLaunch, oldOpen, oldWindows, oldSettle := launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle
	t.Cleanup(func() {
		launchNativeClientFunc, openBrowserFunc, readyWindowsForLaunch, nativeStartupSettle = oldLaunch, oldOpen, oldWindows, oldSettle
	})
	readyWindowsForLaunch = func() readyWindows { return readyWindows{primary: time.Second, retry: time.Second} }
	nativeStartupSettle = 120 * time.Millisecond
	exited := make(chan struct{})
	close(exited)
	launchNativeClientFunc = func(nativeClientLaunch) (*desktopNative, error) {
		return &desktopNative{cmd: &exec.Cmd{}, exited: exited}, nil
	}
	opened := make(chan struct{}, 1)
	openBrowserFunc = func(string) error { opened <- struct{}{}; return nil }
	attached := false
	attach := func(*desktopNative) { attached = true }

	var stderr bytes.Buffer
	if !launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr, attach, nil) {
		t.Fatal("a spawned client was reported as not launched")
	}
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatalf("clean early exit did not open the browser fallback; log:\n%s", stderr.String())
	}
	waitForCondition(t, time.Second, "clean early-exit log", func() bool {
		return strings.Contains(stderr.String(), "exited before its window opened")
	})
	if attached {
		t.Fatal("a clean early-exiting native was attached on the first-start path")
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
	ok := launchNativeWithBrowserFallback(context.Background(), addr, nativeClientLaunch{Path: "/fake/Keel.exe"}, &stderr, func(*desktopNative) {
		t.Error("readiness timeout attached a native")
	}, nil)
	elapsed := time.Since(started)
	if ok {
		t.Fatal("readiness timeout reported a launched native")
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
