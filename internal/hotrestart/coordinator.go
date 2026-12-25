package hotrestart

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// forceCloseGrace is how long the coordinator waits for connection close
// notifications after force-closing a timed-out old session. It is not part of
// the drain deadline; it only lets the bookkeeping settle.
const forceCloseGrace = 100 * time.Millisecond

// Runtime is one kernel runtime serving a project listener.
//
// Serve must block until the session stops accepting (Accept returns
// net.ErrClosed) or ctx ends. It must not close the shared listening socket.
// The coordinator starts Serve in its own goroutine.
type Runtime interface {
	Serve(ctx context.Context, ln net.Listener) error
}

// Quiescer is optionally implemented by a runtime that can stop new work on
// existing connections without rejecting a request whose bytes are already
// being read. The coordinator calls Quiesce after revoking the session, waits
// for all accepted connections to close, and only then calls Drain. HTTPRuntime
// implements it with SetKeepAlivesEnabled(false) + CloseIdleConnections.
//
// A runtime that does not implement Quiescer falls back to Drain-then-wait; it
// must then ensure Drain itself does not reject accepted-but-unread requests.
type Quiescer interface {
	Quiesce()
}

// Drainer is implemented by runtimes that stop accepting and wait for their
// in-flight work. With a Quiescer, Drain runs after the session is idle and
// should only release server state. Without one, it runs first with the drain
// deadline.
type Drainer interface {
	Drain(ctx context.Context) error
}

// CoordinatorConfig wires a Coordinator.
type CoordinatorConfig struct {
	// Gate is the accept gate over the daemon's one listener. Required.
	Gate *Gate
	// DrainTimeout bounds the old runtime's drain (default
	// DefaultDrainTimeout).
	DrainTimeout time.Duration
	// Logger receives restart diagnostics.
	Logger *slog.Logger
	// OnRuntimeError receives a runtime Serve error that was not caused by a
	// session revocation. Optional.
	OnRuntimeError func(rt Runtime, err error)
}

// HandoffResult describes one completed restart.
type HandoffResult struct {
	StartedAt  time.Time
	FinishedAt time.Time
	// TimedOut reports that the old runtime did not drain before the deadline
	// and its remaining connections were force-closed.
	TimedOut bool
	// InFlight and ActiveConns are the old runtime's counts after the drain.
	InFlight    int
	ActiveConns int
	// Err is the drain error, nil for a clean handoff.
	Err error
}

// Coordinator swaps runtimes behind one Gate. It is the integration point for
// kernel-only restarts: the listener stays bound, the new runtime starts
// serving, and the old runtime drains within a bounded deadline.
type Coordinator struct {
	gate         *Gate
	drainTimeout time.Duration
	log          *slog.Logger
	onErr        func(Runtime, error)

	opMu sync.Mutex // serializes Start/Restart/Stop

	mu       sync.Mutex
	runCtx   context.Context
	cancel   context.CancelFunc
	current  Runtime
	session  *Session
	started  bool
	stopped  bool
	restarts int
}

// NewCoordinator builds a coordinator over an existing gate.
func NewCoordinator(cfg CoordinatorConfig) (*Coordinator, error) {
	if cfg.Gate == nil {
		return nil, errors.New("hotrestart: coordinator gate is required")
	}
	if cfg.DrainTimeout <= 0 {
		cfg.DrainTimeout = DefaultDrainTimeout
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Coordinator{
		gate:         cfg.Gate,
		drainTimeout: cfg.DrainTimeout,
		log:          logger,
		onErr:        cfg.OnRuntimeError,
	}, nil
}

// Start activates the first session and starts rt. The runtime's lifetime is
// not tied to ctx's cancellation; use Stop to stop it.
func (c *Coordinator) Start(ctx context.Context, rt Runtime) error {
	if rt == nil {
		return errors.New("hotrestart: runtime is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return errors.New("hotrestart: coordinator already started")
	}
	if c.stopped {
		c.mu.Unlock()
		return ErrGateStopped
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.runCtx = runCtx
	c.cancel = cancel
	c.started = true
	c.mu.Unlock()

	sess, err := c.gate.Activate()
	if err != nil {
		c.mu.Lock()
		c.started = false
		c.cancel()
		c.cancel = nil
		c.runCtx = nil
		c.mu.Unlock()
		return err
	}
	c.mu.Lock()
	c.current = rt
	c.session = sess
	c.mu.Unlock()
	c.serve(runCtx, rt, sess)
	return nil
}

// Restart hands the listener to next. It installs next's session before the
// old runtime stops accepting, then drains the old runtime within the
// coordinator's drain timeout. A drain timeout force-closes the old
// connections; it is reported in the result and does not abort the handoff.
func (c *Coordinator) Restart(ctx context.Context, next Runtime) (*HandoffResult, error) {
	if next == nil {
		return nil, errors.New("hotrestart: runtime is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return nil, errors.New("hotrestart: coordinator is not started")
	}
	if c.stopped {
		c.mu.Unlock()
		return nil, ErrGateStopped
	}
	old := c.current
	oldSess := c.session
	runCtx := c.runCtx
	c.mu.Unlock()

	result := &HandoffResult{StartedAt: time.Now()}
	newSess, err := c.gate.Swap()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.current = next
	c.session = newSess
	c.restarts++
	c.mu.Unlock()
	// The new runtime starts first; the old session is already revoked by Swap
	// and keeps only its accepted connections.
	c.serve(runCtx, next, newSess)

	drainCtx, cancel := context.WithTimeout(ctx, c.drainTimeout)
	drainErr := c.drainRuntime(drainCtx, old, oldSess)
	cancel()

	result.FinishedAt = time.Now()
	result.InFlight = oldSess.InFlight()
	result.ActiveConns = oldSess.ActiveConns()
	if drainErr != nil {
		result.Err = drainErr
		result.TimedOut = errors.Is(drainErr, context.DeadlineExceeded)
	}
	return result, nil
}

// Stop revokes the current session, drains the runtime and closes the gate and
// its listening socket. It is idempotent.
func (c *Coordinator) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return nil
	}
	c.stopped = true
	current := c.current
	sess := c.session
	cancel := c.cancel
	c.mu.Unlock()

	if sess != nil {
		c.gate.Revoke(sess)
	}
	if cancel != nil {
		cancel()
	}
	var err error
	if current != nil && sess != nil {
		drainCtx, cancelDrain := context.WithTimeout(ctx, c.drainTimeout)
		err = c.drainRuntime(drainCtx, current, sess)
		cancelDrain()
	}
	if stopErr := c.gate.Stop(); err == nil {
		err = stopErr
	}
	return err
}

// Restarts reports how many successful handoffs the coordinator performed.
func (c *Coordinator) Restarts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.restarts
}

func (c *Coordinator) serve(runCtx context.Context, rt Runtime, sess *Session) {
	go func() {
		err := rt.Serve(runCtx, sess)
		if err == nil || errors.Is(err, net.ErrClosed) || errors.Is(err, context.Canceled) {
			return
		}
		// A runtime shutting down after its session was revoked may report its
		// own sentinel (for example http.ErrServerClosed); that is normal.
		if sess.Snapshot().Draining {
			return
		}
		if c.onErr != nil {
			c.onErr(rt, err)
		}
		c.log.Warn("hotrestart: runtime serve stopped", "err", err)
	}()
}

// drainRuntime performs the two-phase drain after the session has been revoked.
//
// With a Quiescer, phase one stops keep-alives and closes idle connections, then
// waits for every accepted connection and counted request to finish. Only then
// does phase two call Drain (http.Server.Shutdown). This avoids Shutdown's
// documented behavior of returning a connection without serving a request whose
// headers arrive after inShutdown is set.
//
// Without a Quiescer the runtime's Drain runs first and is responsible for not
// rejecting already-accepted work.
//
// At the deadline the session is force-closed and the runtime is closed; the
// result reports TimedOut. Drain runs in a goroutine so a runtime that ignores
// its context cannot block the coordinator past the deadline.
func (c *Coordinator) drainRuntime(ctx context.Context, rt Runtime, sess *Session) error {
	if q, ok := rt.(Quiescer); ok {
		q.Quiesce()
		if err := sess.WaitIdle(ctx); err != nil {
			return c.hardStop(rt, sess, err)
		}
		if d, ok := rt.(Drainer); ok {
			if err := runDrain(ctx, d); err != nil {
				return c.hardStop(rt, sess, err)
			}
		}
		closeRuntime(rt)
		return nil
	}
	if d, ok := rt.(Drainer); ok {
		if err := runDrain(ctx, d); err != nil {
			return c.hardStop(rt, sess, err)
		}
	}
	if err := sess.WaitIdle(ctx); err != nil {
		return c.hardStop(rt, sess, err)
	}
	closeRuntime(rt)
	return nil
}

// runDrain bounds a runtime's Drain call by ctx. If a runtime ignores its
// context, this goroutine remains until Drain returns, but the coordinator's
// hard stop still proceeds; the buffered channel prevents a send leak.
func runDrain(ctx context.Context, d Drainer) error {
	done := make(chan error, 1)
	go func() { done <- d.Drain(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// hardStop is the bounded-loss path: force-close remaining connections, give
// their close notifications a short grace, and close the runtime.
func (c *Coordinator) hardStop(rt Runtime, sess *Session, cause error) error {
	sess.ForceClose()
	graceCtx, cancel := context.WithTimeout(context.Background(), forceCloseGrace)
	_ = sess.WaitIdle(graceCtx)
	cancel()
	if closer, ok := rt.(io.Closer); ok {
		_ = closer.Close()
	}
	return cause
}

func closeRuntime(rt Runtime) {
	if closer, ok := rt.(io.Closer); ok {
		_ = closer.Close()
	}
}
