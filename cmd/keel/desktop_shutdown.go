// Desktop exit: the tray "Quit Keel" ends the product, not just the window.
//
// `keel start` runs the server, storage, worker and recovery supervisor in ONE
// process, then launches the NSH tray client as a child (`desktopLaunchFor`).
// The tray client is a separate OS process, so quitting it only ended the
// window while the host kept the listener and every in-process service alive —
// the orphan process reported in issue #75. Nothing watched the child:
// `launchNativeClient` was fire-and-forget, and the serve teardown only ran on
// a signal the tray never sends on Windows.
//
// Two triggers converge on one idempotent state machine:
//
//  1. the tray client posts POST /v1/runtime/shutdown with this launch's
//     loopback-only token, then quits (internal/httpapi/desktop.go);
//  2. the host observes the native child exit (tray quit, crash) and treats it
//     as the same trigger: a desktop host with no window is not a product.
//
// The ordered stop is the serve teardown that already exists: cancel the serve
// context -> drain streams -> stop the worker -> http.Server.Shutdown -> close
// stores/plugins. This supervisor bounds that teardown, then terminates the
// native client (and on Windows its Job Object, which also covers WebView2
// grandchildren), so "Quit Keel" cannot leave a server, supervisor or native
// process behind. The reverse direction is the same invariant: when serve
// returns for any other reason (SIGTERM/Ctrl-C, update relaunch), the host
// terminates the native client instead of leaving an app with no server.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/httpapi"
)

const (
	// desktopStopGrace bounds the ordered teardown after a quit request. It
	// MUST outlast serveTeardownBudget (drain + HTTP shutdown + the closers'
	// actual upper bound), because that budget is what the teardown itself
	// enforces: a grace shorter than the budget would force os.Exit before
	// store.Close ran its SQLite WAL checkpoint. The margin absorbs timer
	// overshoot and the scheduling gap between Stop cancelling serve and
	// runServe returning.
	desktopStopGrace = serveTeardownBudget + 10*time.Second
	// desktopNativeExitGrace is how long the host waits for the native client
	// to leave on its own after serve stopped before terminating it.
	desktopNativeExitGrace = 2 * time.Second
	// desktopExitTokenBytes is the length of the per-launch exit capability.
	desktopExitTokenBytes = 32
	// desktopExitTokenEnv carries the capability into the native client. It is
	// granted by web/nsh.json `capabilities.process.env` so the app can read
	// it, and it is regenerated every launch.
	desktopExitTokenEnv = "KEEL_DESKTOP_EXIT_TOKEN"
	// desktopStopSourceOperator labels the POST /v1/runtime/stop trigger that
	// `keel stop` and the in-place upgrade use. It ends the same teardown as
	// the tray client's token request, so the log names which credential asked.
	desktopStopSourceOperator = "operator-stop"
)

// desktopNative is one launched tray client. Its exit is observed exactly once
// (cmd.Wait runs in its launcher goroutine), so the supervisor waits instead of
// polling.
type desktopNative struct {
	cmd    *exec.Cmd
	exited chan struct{}
	err    error // written before exited closes
}

// startDesktopNative launches the tray client in its own process group and
// begins observing its exit. The group is what terminateChild/forceKillChild
// address on Unix; Windows gets CREATE_NEW_PROCESS_GROUP plus the Job Object.
func startDesktopNative(client nativeClientLaunch) (*desktopNative, error) {
	cmd := nativeClientCommand(client)
	prepareChildProcess(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	native := &desktopNative{cmd: cmd, exited: make(chan struct{})}
	go func() {
		native.err = cmd.Wait()
		close(native.exited)
	}()
	return native, nil
}

// desktopExitOptions wires the state machine to its effects. Tests substitute
// every field; production uses the runStartCmd wiring.
type desktopExitOptions struct {
	// Token authenticates the native client's POST /v1/runtime/shutdown.
	Token string
	// Stop cancels the serve context (and the pending client launch), starting
	// the ordered teardown.
	Stop func()
	// Tree is the platform process-tree binding, nil when the platform has none.
	Tree desktopTree
	// Exit ends this host process. The ordered teardown is what normally
	// returns from runServe; this is the timeout path's only way out, because
	// a hung teardown keeps the host's main goroutine inside runServe, so
	// terminating the native tree alone would still leave the host alive.
	Exit func(code int)
	// Log receives the sequence. Nil discards.
	Log *slog.Logger
	// Grace overrides desktopStopGrace (tests scale it down).
	Grace time.Duration
	// NativeGrace overrides desktopNativeExitGrace (tests scale it down).
	NativeGrace time.Duration
}

// desktopExit is the single-exit state machine. Request is idempotent: a
// duplicate trigger shares the first teardown instead of starting a second.
type desktopExit struct {
	opts desktopExitOptions
	log  *slog.Logger

	mu      sync.Mutex
	started bool
	source  string
	at      time.Time
	native  *desktopNative
	watcher sync.Once

	stopOnce      sync.Once
	serveDone     chan struct{}
	serveDoneOnce sync.Once
	serveErr      error

	superviseOnce sync.Once
	superviseDone chan struct{}
	terminateOnce sync.Once
	launchDone    chan struct{}
	launchOnce    sync.Once
}

func newDesktopExit(opts desktopExitOptions) *desktopExit {
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	if opts.Grace <= 0 {
		opts.Grace = desktopStopGrace
	}
	if opts.NativeGrace <= 0 {
		opts.NativeGrace = desktopNativeExitGrace
	}
	return &desktopExit{
		opts:          opts,
		log:           log,
		serveDone:     make(chan struct{}),
		superviseDone: make(chan struct{}),
		launchDone:    make(chan struct{}),
	}
}

// LaunchFinished records that the pending client launch goroutine is done
// (whether it launched a client or gave up). The host joins it after serve
// returns so a late launch cannot outlive the process.
func (d *desktopExit) LaunchFinished() {
	if d == nil {
		return
	}
	d.launchOnce.Do(func() { close(d.launchDone) })
}

// WaitLaunch blocks for the launch goroutine to finish, bounded by the native
// grace. A launch that started after serve stopped is terminated by the
// attach path; this only guarantees the goroutine is not mid-flight when the
// host returns.
func (d *desktopExit) WaitLaunch() {
	if d == nil {
		return
	}
	timer := time.NewTimer(d.opts.NativeGrace)
	defer timer.Stop()
	select {
	case <-d.launchDone:
	case <-timer.C:
		d.log.Warn("desktop exit launch wait elapsed", "grace_ms", d.opts.NativeGrace.Milliseconds())
	}
}

// prepareDesktopExit creates the per-launch exit capability and the platform
// process tree. The token reaches the native client through its environment
// (never the URL or disk) and is regenerated every launch.
func prepareDesktopExit(stderr io.Writer) (string, desktopTree, error) {
	token, err := desktopExitToken()
	if err != nil {
		return "", nil, fmt.Errorf("desktop exit token: %w", err)
	}
	tree, err := newDesktopTree()
	if err != nil {
		// A platform tree is the force-kill path; losing it must not keep the
		// window from opening. The supervisor logs and falls back to the child's
		// process group.
		fmt.Fprintf(stderr, "keel start: desktop process tree unavailable (force-kill falls back to the process group): %v\n", err)
		tree = nil
	}
	return token, tree, nil
}

// desktopExitToken returns a fresh random capability.
func desktopExitToken() (string, error) {
	buf := make([]byte, desktopExitTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HTTPExit exposes the seam the HTTP handler calls. Nil when no desktop exit
// is wired (serve/daemon builds answer 503 on the route).
func (d *desktopExit) HTTPExit() *httpapi.DesktopExit {
	if d == nil {
		return nil
	}
	return &httpapi.DesktopExit{Token: d.opts.Token, Request: func(source string) { d.Request(source) }}
}

// AttachNative hands the launched tray client to the supervisor. A client that
// arrives after the exit started is terminated immediately instead of being
// left behind.
func (d *desktopExit) AttachNative(native *desktopNative) {
	if d == nil || native == nil {
		return
	}
	d.mu.Lock()
	d.native = native
	_, started := d.source, d.started
	d.mu.Unlock()
	if d.opts.Tree != nil {
		if err := d.opts.Tree.assign(native.cmd); err != nil {
			d.log.Warn("desktop exit tree assign", "err", err)
		}
	}
	// A tray quit, a crash and a quit request that raced the exit all mean the
	// same thing: this host has no window left, so it must stop.
	d.watcher.Do(func() {
		go func() {
			<-native.exited
			d.log.Info("desktop exit observed", "source", "native-exit", "err", native.err)
			d.Request("native-exit")
		}()
	})
	if started {
		d.log.Info("desktop exit native attached after exit", "action", "terminate")
		d.terminateNative("late-attach")
	}
}

// Request starts (or shares) the ordered exit. source names the trigger for
// the log: "native-request" (the tray client asked over HTTP), "native-exit"
// (the host observed the child leave).
func (d *desktopExit) Request(source string) {
	if d == nil {
		return
	}
	if source == "" {
		source = "unknown"
	}
	d.mu.Lock()
	if d.started {
		first := d.source
		d.mu.Unlock()
		d.log.Info("desktop exit duplicate", "source", source, "first_source", first)
		return
	}
	d.started = true
	d.source = source
	d.at = time.Now()
	d.mu.Unlock()

	d.log.Info("desktop exit requested", "source", source)
	d.stopOnce.Do(func() {
		d.log.Info("desktop exit step", "source", source, "step", "1/3", "action", "cancel-serve-context")
		if d.opts.Stop != nil {
			d.opts.Stop()
		}
		d.superviseOnce.Do(func() { go d.supervise(source) })
	})
}

// ServeReturned records that runServe finished and wakes the supervisor. Call
// it exactly once, after runServe returns.
func (d *desktopExit) ServeReturned(err error) {
	if d == nil {
		return
	}
	d.serveDoneOnce.Do(func() {
		d.serveErr = err
		close(d.serveDone)
	})
}

// Started reports whether an exit is in progress and its trigger.
func (d *desktopExit) Started() (string, bool) {
	if d == nil {
		return "", false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.source, d.started
}

// Wait blocks until the teardown finished (or its budgets expired). It is
// bounded by Grace + NativeGrace, so the host never hangs on its own exit.
func (d *desktopExit) Wait() {
	if d == nil {
		return
	}
	select {
	case <-d.superviseDone:
	case <-time.After(d.opts.Grace + d.opts.NativeGrace + 5*time.Second):
		d.log.Warn("desktop exit wait overran its bound", "action", "return-anyway")
	}
}

// supervise bounds the ordered teardown and finishes the native tree.
func (d *desktopExit) supervise(source string) {
	defer close(d.superviseDone)
	timer := time.NewTimer(d.opts.Grace)
	defer timer.Stop()
	select {
	case <-d.serveDone:
		if err := d.serveErr; err != nil {
			d.log.Warn("desktop exit serve error", "source", source, "err", err)
		}
		d.log.Info("desktop exit step", "source", source, "step", "2/3",
			"action", "serve-stopped", "elapsed_ms", time.Since(d.at).Milliseconds())
	case <-timer.C:
		// runServe is still inside its own drain/shutdown: the ordered path
		// failed its budget. There is no second way to make the host return,
		// so after the tree is gone the host process must end itself; otherwise
		// "quit" would kill the window and leave the server listening, exactly
		// the orphan this change exists for.
		d.log.Warn("desktop exit timeout", "source", source,
			"waited_ms", time.Since(d.at).Milliseconds(), "grace_ms", d.opts.Grace.Milliseconds(),
			"action", "force-terminate-process-tree")
		d.stopNativeClient(source)
		// Logged here, not deferred: the host exit below does not run defers.
		d.log.Info("desktop exit complete", "source", source,
			"elapsed_ms", time.Since(d.at).Milliseconds(), "forced", true)
		d.forceHostExit(source, 1)
		return
	}
	d.stopNativeClient(source)
	d.log.Info("desktop exit complete", "source", source,
		"elapsed_ms", time.Since(d.at).Milliseconds())
}

// forceHostExit ends this host process after the tree is gone. It is the
// timeout path only: the clean path returns from runServe.
func (d *desktopExit) forceHostExit(source string, code int) {
	if d.opts.Exit == nil {
		// A test or an embedder supplies no exit: the supervisor's work is
		// done and its caller decides.
		d.log.Warn("desktop exit host exit unavailable", "source", source, "code", code)
		return
	}
	d.log.Warn("desktop exit host exit", "source", source, "code", code,
		"action", "terminate-host")
	d.opts.Exit(code)
}

// stopNativeClient waits for the native child, then terminates the tree if it
// is still alive.
func (d *desktopExit) stopNativeClient(source string) {
	d.mu.Lock()
	native := d.native
	d.mu.Unlock()
	if native == nil {
		// The browser fallback has no client to stop; only the tree is released
		// (kill-on-close covers any straggler on Windows).
		d.log.Info("desktop exit step", "source", source, "step", "3/3",
			"action", "close-process-tree", "native", "none")
		if d.opts.Tree != nil {
			d.opts.Tree.close()
		}
		return
	}
	timer := time.NewTimer(d.opts.NativeGrace)
	defer timer.Stop()
	select {
	case <-native.exited:
		d.log.Info("desktop exit step", "source", source, "step", "3/3",
			"action", "native-exited", "native", "self", "err", native.err)
		if d.opts.Tree != nil {
			d.opts.Tree.close()
		}
	case <-timer.C:
		d.terminateNative(source)
	}
}

// terminateNative is the force path: tree-wide termination (Windows; also ends
// WebView2/renderer grandchildren), then the child's process group, then the
// tree handle. It is idempotent and safe to call from the late-attach path.
func (d *desktopExit) terminateNative(source string) {
	d.terminateOnce.Do(func() {
		d.mu.Lock()
		native := d.native
		d.mu.Unlock()
		d.log.Warn("desktop exit native timeout", "source", source,
			"grace_ms", d.opts.NativeGrace.Milliseconds(), "action", "terminate-native")
		if d.opts.Tree != nil {
			d.opts.Tree.terminate()
		}
		if native != nil {
			if err := terminateChild(native.cmd); err != nil {
				d.log.Warn("desktop exit terminate native", "err", err)
			}
			forceKillChild(native.cmd)
		}
		if d.opts.Tree != nil {
			d.opts.Tree.close()
		}
	})
}
