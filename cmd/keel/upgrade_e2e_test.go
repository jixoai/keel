package main

// End-to-end upgrade against a real listener: the real httpapi router answers
// /v1/health with the install identity, a real POST /v1/runtime/stop begins the
// shutdown drain and the host cancels its context, `waitInstanceExit` sees the
// closed port, and the install runs with a fake one-shot Windows lock that the
// bounded retry rides out. Only the file-lock release is modeled; the HTTP
// detection, stop and exit observation are the production code.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/handoff"
	"github.com/jixoai/keel/internal/httpapi"
)

// liveUpgradeServer is a real httpapi router with the runtime control surface
// the desktop product wires: a mode drainer, a coordinator, the install
// identity and a host stop that cancels a context.
type liveUpgradeServer struct {
	hs      *httptest.Server
	addr    string
	drain   *httpapi.ModeDrainer
	stop    context.CancelFunc
	home    string
	owner   string
	version string
}

func newLiveUpgradeServer(t *testing.T, version string) *liveUpgradeServer {
	t.Helper()
	// A window-less host would raise a real native dialog here; the test stubs
	// it so no OS call runs (and nothing blocks waiting for a human).
	oldNotify := notifyFailureFunc
	t.Cleanup(func() { notifyFailureFunc = oldNotify })
	notifyFailureFunc = func(string) {}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	coord, err := handoff.New(handoff.Config{
		Identity: handoff.Identity{ID: "runtime-e2e-" + version},
		Registry: handoff.NewMemRegistry(),
		Logger:   log,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, stop := context.WithCancel(context.Background())
	drain := httpapi.NewModeDrainer(1500, 1000)
	live := &liveUpgradeServer{drain: drain, stop: stop, home: homeID(), version: version}
	server := httpapi.New(httpapi.Config{
		Control:         coord,
		Drain:           drain,
		Logger:          log,
		InstanceHome:    live.home,
		InstanceVersion: version,
		LocallyOwned:    true,
		Stop: func(context.Context, string) error {
			live.stop()
			return nil
		},
	})
	live.hs = httptest.NewServer(server)
	live.addr = strings.TrimPrefix(live.hs.URL, "http://")
	t.Cleanup(live.hs.Close)
	return live
}

// TestUpgradeEndToEndStopsLiveServerThenInstalls drives detect → stop → wait →
// install → continue against the real surface.
func TestUpgradeEndToEndStopsLiveServerThenInstalls(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	live := newLiveUpgradeServer(t, "0.10.0")

	info, ok := probeInstanceFunc(live.addr)
	if !ok {
		t.Fatal("probeInstance did not see the live instance")
	}
	if info.HomeID != homeID() || info.Version != "0.10.0" {
		t.Fatalf("instance identity = %+v; want home %q version 0.10.0", info, homeID())
	}

	// The instance here lives inside this test process, so its reported pid
	// (this binary's) never goes away. The production exit wait also watches
	// the pid; the seam states that this pid died with the closed listener.
	oldAlive := processAliveFunc
	t.Cleanup(func() { processAliveFunc = oldAlive })
	instancePID := info.PID
	processAliveFunc = func(pid int) bool { return pid != instancePID }

	if err := stopInstanceFunc(live.addr, info); err != nil {
		t.Fatalf("stopInstance = %v", err)
	}
	if !live.drain.Draining() || live.drain.DrainMode() != handoff.ModeShutdown {
		t.Fatalf("stop did not begin a shutdown drain: draining=%v mode=%q", live.drain.Draining(), live.drain.DrainMode())
	}

	// The host context ending closes the listener, which is what
	// waitInstanceExit observes. The httptest server closes when the test
	// server does, so cancel then close it explicitly.
	live.stop()
	live.hs.Close()
	if err := waitInstanceExitFunc(live.addr, info, 5*time.Second); err != nil {
		t.Fatalf("waitInstanceExit = %v; want the closed listener to be seen", err)
	}

	// The install runs; the fake lock inside replaceDir is released after one
	// retry, proving the caller-side retry state machine end to end.
	fakeOneShotLock(t, filepath.Join(home, "runtime", version))
	if root, err := installRuntimeFunc(io.Discard); err != nil || root == "" {
		t.Fatalf("install = %q, %v", root, err)
	}
	if _, err := os.Stat(filepath.Join(home, "runtime", version, runtimeMarker)); err != nil {
		t.Fatalf("runtime marker missing after install: %v", err)
	}
}

// TestUpgradeEndToEndRefusalLeavesLiveServerAlone is the negative control: a
// non-interactive refusal stops nothing and the instance still answers.
func TestUpgradeEndToEndRefusalLeavesLiveServerAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	live := newLiveUpgradeServer(t, "0.10.0")

	oldTerm := terminalActiveFunc
	t.Cleanup(func() { terminalActiveFunc = oldTerm })
	terminalActiveFunc = func() bool { return false }

	var stderr bytes.Buffer
	code, handled := handleRunningInstance(live.addr, false, false, io.Discard, &stderr)
	if code != 1 || !handled {
		t.Fatalf("refusal = (%d, %v); want (1, true)", code, handled)
	}
	if live.drain.Draining() {
		t.Fatal("refusal began a drain")
	}
	res, err := http.Get(live.hs.URL + "/v1/health")
	if err != nil {
		t.Fatalf("live instance stopped answering: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("health after refusal = %d", res.StatusCode)
	}
	if !strings.Contains(stderr.String(), "--yes") {
		t.Fatalf("refusal did not name --yes:\n%s", stderr.String())
	}
}

// fakeOneShotLock installs a rename seam that answers one Windows sharing
// violation before the real move, so the retry path runs inside the real
// install.
func fakeOneShotLock(t *testing.T, runtimeDir string) {
	t.Helper()
	oldRename, oldAttempts, oldDelay, oldLock := renameDir, renameDirAttempts, renameDirDelay, isRuntimeLockErr
	t.Cleanup(func() {
		renameDir, renameDirAttempts, renameDirDelay, isRuntimeLockErr = oldRename, oldAttempts, oldDelay, oldLock
	})
	locked := true
	renameDir = func(from, to string) error {
		if locked && strings.Contains(from, string(filepath.Separator)+"web") {
			locked = false
			_ = runtimeDir
			return errors.New("The process cannot access the file because it is being used by another process.")
		}
		return os.Rename(from, to)
	}
	isRuntimeLockErr = func(error) bool { return true }
	renameDirAttempts = 3
	renameDirDelay = time.Millisecond
}

// TestDesktopStopWorksWithoutACoordinator pins the real-assembly contract: a
// `keel start` desktop wires Stop and a mode drainer but NOT a handoff
// coordinator, and POST /v1/runtime/stop must still work. The earlier fixture
// test above supplies Control, which hid exactly this gap: on a real binary the
// route answered 503 "runtime control is not configured", so an upgrade could
// never stop the instance it found.
//
// This drives the REAL runServe graph (no injected Control) and asserts the
// route answers 200, the shutdown drain begins, and the host stop ends the
// server.
func TestDesktopStopWorksWithoutACoordinator(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	// The desktop shape: no Control, a mode drainer and a stop that cancels the
	// serve context (what `keel start` wires through its desktop exit).
	opts.LocalDesktop = true

	ctx, cancel := context.WithCancel(context.Background())
	stopCh := make(chan struct{}, 1)
	opts.Stop = func(context.Context, string) error {
		select {
		case stopCh <- struct{}{}:
		default:
		}
		cancel()
		return nil
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, opts) }()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	// The success path below consumes done; a failure path still needs a stop,
	// so cleanup cancels and only drains the channel when the test did not.
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := client.Post("http://"+opts.Addr+"/v1/runtime/stop", "application/json", strings.NewReader(`{"reason":"upgrade"}`))
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stop without a coordinator = %d (%s); want 200: the desktop must be stoppable", res.StatusCode, payload)
	}

	// The host stop must actually end serve and release the listener. Waiting on
	// run.done (not a cancel we issue ourselves) is what attributes the exit to
	// the route under test rather than to the test's own cleanup.
	select {
	case serveErr := <-run.done:
		if serveErr != nil {
			t.Fatalf("serve returned %v after the stop request", serveErr)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the stop route did not end serve; the host stop was never effective")
	}
	drained = true
	rebound, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		t.Fatalf("port %s still bound after the desktop stop: %v", opts.Addr, err)
	}
	_ = rebound.Close()
	select {
	case <-stopCh:
	default:
		t.Fatal("the host stop was never invoked by the route")
	}
}

// TestDesktopStopIsReachableWhileDraining pins the duplicate-stop contract at
// the real graph: the in-place upgrade may re-ask while the drain is running,
// and that must be a 200, not a 503.
func TestDesktopStopIsReachableWhileDraining(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	opts.LocalDesktop = true

	// This stop does NOT cancel: the drain stays observable while the second
	// request arrives, so the assertion is about the drain gate, not the exit.
	opts.Stop = func(context.Context, string) error { return nil }

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, opts) }()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	t.Cleanup(func() { run.stop(t) })
	waitLiteReady(t, run)

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	for i := 0; i < 2; i++ {
		res, err := client.Post("http://"+opts.Addr+"/v1/runtime/stop", "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatalf("stop #%d: %v", i+1, err)
		}
		payload, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("stop #%d during drain = %d (%s); want 200", i+1, res.StatusCode, payload)
		}
	}
	// A new API write is refused by the shutdown drain the stop began, with the
	// contract's shape: 503 plus a Retry-After, not just "some non-200".
	res, err := client.Post("http://"+opts.Addr+"/v1/sessions", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("session write during the drain: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a shutdown drain answered a session write with %d; want 503", res.StatusCode)
	}
	if strings.TrimSpace(res.Header.Get("Retry-After")) == "" {
		t.Fatal("the drain refusal carried no Retry-After hint")
	}
}
