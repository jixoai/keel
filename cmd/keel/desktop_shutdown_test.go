package main

import (
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/jobqueue"
)

// fakeTree records what the supervisor asked the platform tree to do. It lets
// the state-machine tests run the real supervisor with no OS process.
type fakeTree struct {
	mu         sync.Mutex
	assigns    int
	terminates int
	closes     int
	assignErr  error
}

func (f *fakeTree) assign(*exec.Cmd) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.assigns++
	return f.assignErr
}

func (f *fakeTree) terminate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminates++
}

func (f *fakeTree) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
}

func (f *fakeTree) counts() (assigns, terminates, closes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.assigns, f.terminates, f.closes
}

// newTestExit builds a supervisor with millisecond budgets. Nothing is
// launched: the native child is simulated by a closed exit channel. The sink
// is synchronized because the native watcher may still log after Wait returns.
func newTestExit(t *testing.T, tree desktopTree, native *desktopNative) (*desktopExit, *syncBuffer, *atomic.Int32) {
	t.Helper()
	var buf syncBuffer
	var stopped atomic.Int32
	exit := newDesktopExit(desktopExitOptions{
		Token:       "test-token",
		Stop:        func() { stopped.Add(1) },
		Tree:        tree,
		Log:         slog.New(slog.NewTextHandler(&buf, nil)),
		Grace:       300 * time.Millisecond,
		NativeGrace: 50 * time.Millisecond,
	})
	if native != nil {
		exit.AttachNative(native)
	}
	return exit, &buf, &stopped
}

// exitRecorder records the host-exit request the timeout path issues.
type exitRecorder struct {
	mu    sync.Mutex
	codes []int
}

func (e *exitRecorder) exit(code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.codes = append(e.codes, code)
}

func (e *exitRecorder) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.codes)
}

// exitedNative is a child that already left: the exit channel is closed.
func exitedNative() *desktopNative {
	native := &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}
	close(native.exited)
	return native
}

// runningNative is a child that never leaves: the supervisor must terminate it
// after the native grace.
func runningNative() *desktopNative {
	// A zero *exec.Cmd is enough: the fake tree records termination and
	// terminateChild on a nil Process is a documented no-op.
	return &desktopNative{cmd: &exec.Cmd{}, exited: make(chan struct{})}
}

// TestDesktopExitStopsServeThenLeavesNativeAlone is the clean path: the quit
// request cancels serve, serve returns inside the grace, the child already
// exited, and the tree is released without a forced termination.
func TestDesktopExitStopsServeThenLeavesNativeAlone(t *testing.T) {
	tree := &fakeTree{}
	exit, log, stopped := newTestExit(t, tree, exitedNative())
	recorder := &exitRecorder{}
	exit.opts.Exit = recorder.exit

	exit.Request("native-request")
	if got := stopped.Load(); got != 1 {
		t.Fatalf("Stop ran %d times, want 1", got)
	}
	exit.ServeReturned(nil)
	exit.Wait()

	// The clean path returns from runServe (exit status 0); the supervisor must
	// not take its forced host-exit branch.
	if recorder.count() != 0 {
		t.Fatalf("clean exit requested host exit %d times, want 0", recorder.count())
	}
	_, terminates, closes := tree.counts()
	if terminates != 0 {
		t.Fatalf("clean exit terminated the tree %d times, want 0", terminates)
	}
	if closes != 1 {
		t.Fatalf("tree closed %d times, want 1", closes)
	}
	// The sequence must be observable: request, cancel, serve-stopped, native,
	// complete. An operator diagnosing a future orphan needs those lines.
	for _, want := range []string{
		"desktop exit requested", "source=native-request",
		"step=1/3", "cancel-serve-context",
		"step=2/3", "serve-stopped",
		"step=3/3", "native-exited",
		"desktop exit complete",
	} {
		if !strings.Contains(log.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, log.String())
		}
	}
	if strings.Contains(log.String(), "desktop exit timeout") {
		t.Fatalf("clean exit reported a timeout; log:\n%s", log.String())
	}
}

// TestDesktopExitTimeoutForceTerminates pins the bounded exit: serve never
// returns, so the supervisor logs the timeout, terminates the tree and kills
// the child's process group after the native grace.
func TestDesktopExitTimeoutForceTerminates(t *testing.T) {
	tree := &fakeTree{}
	recorder := &exitRecorder{}
	exit, log, _ := newTestExit(t, tree, runningNative())
	exit.opts.Exit = recorder.exit

	exit.Request("native-request")
	// Serve never returns: the grace timer is the only bound.
	exit.Wait()

	_, terminates, closes := tree.counts()
	if terminates != 1 {
		t.Fatalf("timeout terminated the tree %d times, want 1", terminates)
	}
	if closes != 1 {
		t.Fatalf("tree closed %d times, want 1", closes)
	}
	// A hung teardown keeps the host inside runServe, so the timeout path must
	// end the host itself; otherwise the window dies and the server keeps
	// listening (the orphan from issue #75).
	if recorder.count() != 1 {
		t.Fatalf("timeout host exits = %d, want 1", recorder.count())
	}
	if code := recorder.codes[0]; code != 1 {
		t.Fatalf("forced host exit code = %d, want 1", code)
	}
	for _, want := range []string{
		"desktop exit timeout", "force-terminate-process-tree", "terminate-native", "terminate-host",
		"forced=true",
	} {
		if !strings.Contains(log.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, log.String())
		}
	}
}

// TestDesktopExitIsIdempotent pins the single-exit contract: a request and the
// child-exit watch racing each other share one teardown, and a second request
// never calls Stop again.
func TestDesktopExitIsIdempotent(t *testing.T) {
	tree := &fakeTree{}
	exit, log, stopped := newTestExit(t, tree, runningNative())

	exit.Request("native-request")
	if _, started := exit.Started(); !started {
		t.Fatal("exit not marked started")
	}
	// The same trigger arrives from the child watch.
	exit.Request("native-exit")
	exit.Request("")
	exit.ServeReturned(nil)
	exit.Wait()

	if got := stopped.Load(); got != 1 {
		t.Fatalf("Stop ran %d times, want 1", got)
	}
	if count := strings.Count(log.String(), "desktop exit duplicate"); count != 2 {
		t.Fatalf("duplicate log lines = %d, want 2; log:\n%s", count, log.String())
	}
}

// TestDesktopExitNativeExitTriggersHostExit pins the reverse observation: a
// tray quit that never sent the HTTP request must still end the host. This is
// the crash/kill path that made the orphan possible in the first place.
func TestDesktopExitNativeExitTriggersHostExit(t *testing.T) {
	tree := &fakeTree{}
	native := runningNative()
	exit, log, stopped := newTestExit(t, tree, native)
	// Let the child leave: the attach watcher fires and must request the exit.
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(native.exited)
	}()
	deadline := time.After(2 * time.Second)
	for {
		if _, started := exit.Started(); started {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("child exit did not start the host exit; log:\n%s", log.String())
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	exit.ServeReturned(nil)
	exit.Wait()
	if got := stopped.Load(); got != 1 {
		t.Fatalf("Stop ran %d times, want 1", got)
	}
	if !strings.Contains(log.String(), "source=native-exit") {
		t.Fatalf("log does not name the observed trigger; log:\n%s", log.String())
	}
}

// TestDesktopExitLateAttachTerminates pins the race: a client that finished
// launching after the exit started is terminated instead of being left behind
// with no host.
func TestDesktopExitLateAttachTerminates(t *testing.T) {
	tree := &fakeTree{}
	exit, log, _ := newTestExit(t, tree, nil)
	exit.Request("native-request")
	exit.AttachNative(runningNative())
	exit.ServeReturned(nil)
	exit.Wait()

	_, terminates, closes := tree.counts()
	if terminates != 1 {
		t.Fatalf("late attach terminated the tree %d times, want 1", terminates)
	}
	if closes != 1 {
		t.Fatalf("tree closed %d times, want 1", closes)
	}
	if !strings.Contains(log.String(), "native attached after exit") {
		t.Fatalf("log missing the late-attach warning; log:\n%s", log.String())
	}
}

// TestDesktopExitBrowserFallbackClosesTree pins the browser path: no native
// child, so the tree handle is simply released (kill-on-close covers
// stragglers on Windows).
func TestDesktopExitBrowserFallbackClosesTree(t *testing.T) {
	tree := &fakeTree{}
	exit, log, _ := newTestExit(t, tree, nil)
	exit.Request("native-request")
	exit.ServeReturned(nil)
	exit.Wait()
	assigns, terminates, closes := tree.counts()
	if assigns != 0 {
		t.Fatalf("browser fallback assigned a process %d times", assigns)
	}
	if terminates != 0 {
		t.Fatalf("browser fallback terminated the tree %d times", terminates)
	}
	if closes != 1 {
		t.Fatalf("tree closed %d times, want 1", closes)
	}
	if !strings.Contains(log.String(), "native=none") {
		t.Fatalf("log does not say there was no native client; log:\n%s", log.String())
	}
}

// TestDesktopExitHTTPExitNilWithoutDesktop pins the wiring boundary: a serve or
// daemon build exposes no exit seam, so the route answers 503.
func TestDesktopExitHTTPExitNilWithoutDesktop(t *testing.T) {
	var exit *desktopExit
	if got := exit.HTTPExit(); got != nil {
		t.Fatalf("nil supervisor exposed an exit seam: %+v", got)
	}
	if _, started := exit.Started(); started {
		t.Fatal("nil supervisor reported a started exit")
	}
	exit.Request("native-request") // must not panic
	exit.Wait()
}

// TestDesktopExitTokenIsFreshPerLaunch pins the capability: two launches must
// not share a token, or a stale client could end a later host.
func TestDesktopExitTokenIsFreshPerLaunch(t *testing.T) {
	first, err := desktopExitToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := desktopExitToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != desktopExitTokenBytes*2 {
		t.Fatalf("token length = %d, want %d hex chars", len(first), desktopExitTokenBytes*2)
	}
	if first == second {
		t.Fatal("two launches shared the same exit token")
	}
}

// TestNativeClientCommandCarriesExitToken pins the client half of the wire: the
// token travels in the environment (granted by nsh.json), never in Args.
func TestNativeClientCommandCarriesExitToken(t *testing.T) {
	cmd := nativeClientCommand(nativeClientLaunch{
		Path:  "/tmp/Keel",
		Args:  []string{"--api-base=http://127.0.0.1:13750"},
		Env:   []string{"KEEL_AGENT_URL=http://127.0.0.1:13750"},
		token: "t0ken",
	})
	joined := strings.Join(cmd.Env, "\n")
	if !strings.Contains(joined, desktopExitTokenEnv+"=t0ken") {
		t.Fatalf("env does not carry %s; env:\n%s", desktopExitTokenEnv, joined)
	}
	for _, arg := range cmd.Args {
		if strings.Contains(arg, "t0ken") {
			t.Fatalf("token leaked into argv: %v", cmd.Args)
		}
	}
	// A launch with no token must not export an empty variable (an empty
	// value would read as "desktop with no capability" in the client).
	plain := nativeClientCommand(nativeClientLaunch{Path: "/tmp/Keel"})
	if strings.Contains(strings.Join(plain.Env, "\n"), desktopExitTokenEnv+"=") {
		t.Fatalf("tokenless launch exported %s", desktopExitTokenEnv)
	}
}

// TestNativeClientCommandStripsInheritedExitToken pins the token's authority:
// the capability is per launch, so a stale value inherited from the parent
// environment must never reach the child (only the explicit token does), and a
// tokenless launch must carry none at all.
func TestNativeClientCommandStripsInheritedExitToken(t *testing.T) {
	t.Setenv(desktopExitTokenEnv, "stale-parent-token")
	t.Setenv("KEEL_SECRET_KEY", "parent-secret")

	cmd := nativeClientCommand(nativeClientLaunch{
		Path:  "/tmp/Keel",
		token: "fresh-token",
	})
	var tokens, secrets int
	for _, entry := range cmd.Env {
		switch {
		case strings.HasPrefix(entry, desktopExitTokenEnv+"="):
			tokens++
			if entry != desktopExitTokenEnv+"=fresh-token" {
				t.Fatalf("inherited token reached the child: %q", entry)
			}
		case strings.HasPrefix(entry, "KEEL_SECRET_KEY="):
			secrets++
		}
	}
	if tokens != 1 {
		t.Fatalf("exit token entries = %d, want exactly the fresh one", tokens)
	}
	if secrets != 0 {
		t.Fatalf("KEEL_SECRET_KEY reached the client %d times", secrets)
	}

	plain := nativeClientCommand(nativeClientLaunch{Path: "/tmp/Keel"})
	for _, entry := range plain.Env {
		if strings.HasPrefix(entry, desktopExitTokenEnv+"=") {
			t.Fatalf("tokenless launch inherited %q", entry)
		}
	}
}

// TestDesktopStopGraceOutlastsServeTeardown pins the relation issue #98 is
// about: the supervisor's grace must be strictly larger than the serve
// teardown's own budget, and that budget must cover every phase it bounds
// (drain + HTTP shutdown + the context-aware closers + the store reserve).
func TestDesktopStopGraceOutlastsServeTeardown(t *testing.T) {
	// Concrete arithmetic, not just a relation: 3s SSE drain + 5s notification
	// sweep drain + 10s HTTP shutdown + (product 10s + service loadout 10s +
	// bash manager 15s + store reserve 10s) = 63s; the supervisor's grace is 73s.
	if serveDrainWindow != 3*time.Second {
		t.Fatalf("serveDrainWindow = %s, want 3s", serveDrainWindow)
	}
	if serveSweepDrainWindow != 5*time.Second {
		t.Fatalf("serveSweepDrainWindow = %s, want 5s", serveSweepDrainWindow)
	}
	if serveShutdownTimeout != 10*time.Second {
		t.Fatalf("serveShutdownTimeout = %s, want 10s", serveShutdownTimeout)
	}
	if jobqueue.CloseWait != 15*time.Second {
		t.Fatalf("jobqueue.CloseWait = %s, want 15s", jobqueue.CloseWait)
	}
	if serveStoreCloseReserve != 10*time.Second {
		t.Fatalf("serveStoreCloseReserve = %s, want 10s", serveStoreCloseReserve)
	}
	if want := 2*serveShutdownTimeout + jobqueue.CloseWait + serveStoreCloseReserve; serveCloserBudget != want {
		t.Fatalf("serveCloserBudget = %s, want %s", serveCloserBudget, want)
	}
	if want := serveDrainWindow + serveSweepDrainWindow + serveShutdownTimeout + serveCloserBudget; serveTeardownBudget != want {
		t.Fatalf("serveTeardownBudget = %s, want sse-drain+sweep-drain+http+closers = %s", serveTeardownBudget, want)
	}
	if want := 63 * time.Second; serveTeardownBudget != want {
		t.Fatalf("serveTeardownBudget = %s, want the documented 63s", serveTeardownBudget)
	}
	if want := 73 * time.Second; desktopStopGrace != want {
		t.Fatalf("desktopStopGrace = %s, want the documented 73s", desktopStopGrace)
	}
	if desktopStopGrace <= serveTeardownBudget {
		t.Fatalf("desktopStopGrace = %s must outlast serveTeardownBudget = %s", desktopStopGrace, serveTeardownBudget)
	}
	// The margin must leave the store reserve intact even if every bounded
	// closer spends its full cap: the WAL checkpoint still runs before the
	// supervisor's forced path can fire.
	if desktopStopGrace < serveTeardownBudget+serveStoreCloseReserve {
		t.Fatalf("desktopStopGrace = %s leaves less than the %s store reserve after the budget",
			desktopStopGrace, serveStoreCloseReserve)
	}
}

// TestStartDesktopNativeRealUnixChild exercises the real process path the
// supervisor uses (the other tests use a zero *exec.Cmd): Start, the exit
// observation goroutine and Wait on a real Unix `sleep` child.
func TestStartDesktopNativeRealUnixChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process-group path")
	}
	native, err := startDesktopNative(nativeClientLaunch{
		Path: "/bin/sleep",
		Args: []string{"0.15"},
	})
	if err != nil {
		t.Fatalf("start native: %v", err)
	}
	t.Cleanup(func() { forceKillChild(native.cmd) }) // no-op once reaped
	select {
	case <-native.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("native sleep child did not exit")
	}
	if native.err != nil {
		t.Fatalf("native sleep exit = %v, want nil", native.err)
	}
}
