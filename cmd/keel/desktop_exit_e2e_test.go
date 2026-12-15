package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/jobqueue"
)

// TestDesktopExitEndsServeEndToEnd drives the whole desktop exit chain with the
// real runServe graph: the lite SQLite project, the real HTTP route, the real
// state machine and the real serve teardown. It is the acceptance that a quit
// request ends the host instead of leaving a listener behind.
func TestDesktopExitEndsServeEndToEnd(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener

	ctx, cancel := context.WithCancel(context.Background())
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	exit := newDesktopExit(desktopExitOptions{
		Token: desktopTestTokenForE2E,
		Stop:  cancel,
		Log:   log,
		Grace: 20 * time.Second,
	})
	opts.DesktopExit = exit.HTTPExit()

	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	// The exit request consumes done; a failure path still needs a stop, so this
	// cleanup cancels and only drains the channel when the test did not.
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	base := "http://" + opts.Addr
	client := &http.Client{Timeout: 5 * time.Second}

	// A wrong token must not end the host.
	request, err := http.NewRequest(http.MethodPost, base+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", "wrong")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", response.StatusCode)
	}
	select {
	case <-done:
		t.Fatal("a rejected request stopped the host")
	default:
	}

	// The real token ends the host: the route answers 202, serve returns and the
	// listener is released.
	request, err = http.NewRequest(http.MethodPost, base+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("exit request status = %d, want 202", response.StatusCode)
	}

	select {
	case serveErr := <-done:
		drained = true
		if serveErr != nil {
			t.Fatalf("serve returned %v after a quit request", serveErr)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not stop after the quit request")
	}
	exit.Wait()

	// The port must be free: a fresh bind is the operator-visible truth.
	rebound, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		t.Fatalf("port %s still bound after exit: %v", opts.Addr, err)
	}
	_ = rebound.Close()

	for _, want := range []string{
		"desktop exit requested", "source=native-request",
		"step=1/3", "step=2/3", "serve-stopped",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "desktop exit timeout") {
		t.Fatalf("clean exit reported a timeout; log:\n%s", buf.String())
	}
}

const desktopTestTokenForE2E = "e2e-desktop-exit-token-0123456789"

// TestDesktopExitWithoutNativeStillStopsHost pins the browser-fallback branch of
// the seed: a desktop launch with no client (nil observation) still ends on the
// request, so an embedder or a build without a payload keeps one exit semantic.
func TestDesktopExitWithoutNativeStillStopsHost(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token: desktopTestTokenForE2E,
		Stop:  cancel,
		Log:   slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		Grace: 20 * time.Second,
	})
	opts.DesktopExit = exit.HTTPExit()
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	// The exit request consumes done; a failure path still needs a stop.
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", response.StatusCode)
	}
	select {
	case <-done:
		drained = true
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not stop")
	}
	exit.Wait()
}

// TestDesktopExitWithBackgroundBashJobStillCheckpoints is the issue #98
// regression: a quit while the bash job manager owns a live background job must
// still finish the ordered teardown inside the derived grace, reach store.Close
// and never take the forced os.Exit path.
func TestDesktopExitWithBackgroundBashJobStillCheckpoints(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the bash carrier is Unix-only (task 6.7 tracks Windows real-device validation)")
	}
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	opts.TenantID = localTenantID
	// Scale the teardown budget down; the production relation (grace derived
	// from the whole budget) is what the constant test pins. The budget is
	// generous enough that a slow CI shell cancellation still finishes.
	opts.teardownBudget = 15 * time.Second
	var logs bytes.Buffer
	opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
	bashReady := make(chan *jobqueue.Manager, 1)
	opts.onBashReady = func(manager *jobqueue.Manager) { bashReady <- manager }

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token:       desktopTestTokenForE2E,
		Stop:        cancel,
		Log:         opts.Log,
		Grace:       opts.teardownBudget + 5*time.Second,
		NativeGrace: 100 * time.Millisecond,
	})
	opts.DesktopExit = exit.HTTPExit()
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	var manager *jobqueue.Manager
	select {
	case manager = <-bashReady:
	case <-time.After(10 * time.Second):
		t.Fatal("bash manager was not assembled")
	}
	// A real background job: a positive Timeout makes Run return after that
	// window and leaves the job running (a timeout never kills), so the
	// manager's Close is what has to cancel and join the live shell.
	result, err := manager.Run(context.Background(), localTenantID, uuid.Nil, jobqueue.RunRequest{
		Command: "sleep 30",
		Timeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("start background bash job: %v", err)
	}
	if result.JobID == nil {
		t.Fatalf("background bash job has no id: %#v", result)
	}

	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("exit request status = %d, want 202", response.StatusCode)
	}
	select {
	case serveErr := <-done:
		drained = true
		if serveErr != nil {
			t.Fatalf("serve returned %v after a quit request", serveErr)
		}
	case <-time.After(35 * time.Second):
		t.Fatal("serve did not stop with a live background bash job")
	}
	exit.Wait()

	for _, want := range []string{"store closed", "keel serve stopped"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, logs.String())
		}
	}
	for _, unwanted := range []string{"desktop exit timeout", "forced=true"} {
		if strings.Contains(logs.String(), unwanted) {
			t.Fatalf("normal quit with a background job took the forced path (%q); log:\n%s", unwanted, logs.String())
		}
	}
}

// blockingSettleWorkspace models a background job's workspace settle stuck in a
// store/upload call: it returns only when the close context is canceled. It
// replaces the production layer workspace so the test can prove the manager's
// CloseContext passes the host's teardown deadline into the session close.
type blockingSettleWorkspace struct {
	settle   time.Duration
	entered  chan struct{}
	finished chan struct{}
	once     sync.Once
}

func (w *blockingSettleWorkspace) Mount(ctx context.Context) (bashbridge.Mount, error) {
	mount, err := bashbridge.TempDirWorkspace{}.Mount(ctx)
	if err != nil {
		return mount, err
	}
	mount.Finish = func(closeCtx context.Context) error {
		w.once.Do(func() { close(w.entered) })
		defer close(w.finished)
		timer := time.NewTimer(w.settle)
		defer timer.Stop()
		select {
		case <-timer.C:
			return errors.New("test: settle ignored the close deadline")
		case <-closeCtx.Done():
			return closeCtx.Err()
		}
	}
	return mount, nil
}

// TestDesktopExitBoundsBlockedJobCapture is the P1 regression the review asked
// for: a real session job whose workspace settle blocks must not hold the
// teardown past its budget. The old path detached the settle (WithoutCancel +
// 30s) so wg.Wait outlived desktopStopGrace and forced os.Exit(1) before
// store.Close; the close context now reaches the capture, the manager joins,
// and the store still checkpoints.
func TestDesktopExitBoundsBlockedJobCapture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the bash carrier is Unix-only (task 6.7 tracks Windows real-device validation)")
	}
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	opts.TenantID = localTenantID
	// Scale the whole teardown; the production relation (grace derived from the
	// budget) is pinned by TestDesktopStopGraceOutlastsServeTeardown.
	opts.teardownBudget = 6 * time.Second
	workspace := &blockingSettleWorkspace{
		settle:   12 * time.Second,
		entered:  make(chan struct{}),
		finished: make(chan struct{}),
	}
	opts.bashWorkspace = workspace
	var logs bytes.Buffer
	opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
	bashReady := make(chan *jobqueue.Manager, 1)
	opts.onBashReady = func(manager *jobqueue.Manager) { bashReady <- manager }

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token:       desktopTestTokenForE2E,
		Stop:        cancel,
		Log:         opts.Log,
		Grace:       opts.teardownBudget + 3*time.Second,
		NativeGrace: 100 * time.Millisecond,
	})
	opts.DesktopExit = exit.HTTPExit()
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	var manager *jobqueue.Manager
	select {
	case manager = <-bashReady:
	case <-time.After(10 * time.Second):
		t.Fatal("bash manager was not assembled")
	}
	// A real session identity + a real background job: the job's session closes
	// through the workspace settle this test blocks.
	sessionID := uuid.New()
	jobCtx := bashbridge.WithSessionIdentity(context.Background(), bashbridge.SessionIdentity{
		TenantID:  localTenantID,
		SessionID: sessionID,
	})
	result, err := manager.Run(jobCtx, localTenantID, sessionID, jobqueue.RunRequest{
		Command: "sleep 30",
		Timeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("start background bash job: %v", err)
	}
	if result.JobID == nil {
		t.Fatalf("background bash job has no id: %#v", result)
	}

	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("exit request status = %d, want 202", response.StatusCode)
	}
	select {
	case serveErr := <-done:
		drained = true
		if serveErr != nil {
			t.Fatalf("serve returned %v after a quit request", serveErr)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not stop with a blocked background job settle")
	}
	exit.Wait()

	// The settle must be over before serve returns: the closers run before
	// store.Close, and a join that leaves the job writer alive would race the
	// WAL checkpoint. This is what distinguishes a bounded join from abandoning
	// the goroutine at the deadline.
	select {
	case <-workspace.finished:
	default:
		t.Fatal("serve returned while the background job's settle was still running")
	}
	select {
	case <-workspace.entered:
	default:
		t.Fatal("the background job never attempted its workspace settle")
	}
	// "notification sweeps drained" pins the teardown's drain call site
	// (drainNotificationSweeps, #349 stage 4 review P2-5) inside the real ordered
	// shutdown: the helper tests cover the waiting itself, this proves serve calls
	// it before the closers.
	for _, want := range []string{"store closed", "notification sweeps drained"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, logs.String())
		}
	}
	for _, unwanted := range []string{"desktop exit timeout", "forced=true"} {
		if strings.Contains(logs.String(), unwanted) {
			t.Fatalf("blocked job settle forced the host (%q); log:\n%s", unwanted, logs.String())
		}
	}
}

// TestDesktopExitTeardownBudgetCoversSlowClosers simulates slow in-flight
// teardown work (the shape of an in-flight run) inside a scaled-down budget.
// The one deadline must still leave room for store.Close: a normal stop cannot
// be forced just because the closers ran long.
func TestDesktopExitTeardownBudgetCoversSlowClosers(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	opts.teardownBudget = 5 * time.Second
	opts.teardownCloser = func(ctx context.Context) {
		// Consume well under the budget, leaving the reserved store slice.
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
		}
	}
	var logs bytes.Buffer
	opts.Log = slog.New(slog.NewTextHandler(&logs, nil))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token:       desktopTestTokenForE2E,
		Stop:        cancel,
		Log:         opts.Log,
		Grace:       opts.teardownBudget + 2*time.Second,
		NativeGrace: 50 * time.Millisecond,
	})
	opts.DesktopExit = exit.HTTPExit()
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	started := time.Now()
	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("exit request status = %d, want 202", response.StatusCode)
	}
	select {
	case serveErr := <-done:
		drained = true
		if serveErr != nil {
			t.Fatalf("serve returned %v after a quit request", serveErr)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop inside the teardown budget")
	}
	exit.Wait()
	if elapsed := time.Since(started); elapsed < time.Second {
		t.Fatalf("slow closer did not run (elapsed %s)", elapsed)
	}
	if !strings.Contains(logs.String(), "store closed") {
		t.Fatalf("store.Close was skipped after slow closers; log:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), "desktop exit timeout") || strings.Contains(logs.String(), "forced=true") {
		t.Fatalf("slow closers forced the host; log:\n%s", logs.String())
	}
}
