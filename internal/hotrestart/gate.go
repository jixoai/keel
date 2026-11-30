package hotrestart

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sort"
	"sync"
	"time"
)

// Gate errors.
var (
	ErrGateStopped   = errors.New("hotrestart: gate is stopped")
	ErrSessionActive = errors.New("hotrestart: a session is already active")
)

const (
	defaultSessionQueue = 256
	gateAcceptQueue     = 256
	maxAcceptFailures   = 100
)

// GateOptions configures a Gate.
type GateOptions struct {
	// Logger receives accept-loop diagnostics.
	Logger *slog.Logger
	// MaxSessionQueue bounds connections accepted but not yet accepted by the
	// runtime. When full the gate stops accepting, applying TCP backpressure
	// instead of dropping connections (default 256).
	MaxSessionQueue int
}

// Gate is the single accept path over one listening socket. Every kernel
// runtime is served through a Session; the Gate owns the only goroutine that
// calls Accept on the socket, so two runtimes can never race for connections.
//
// A restart swaps the session: connections accepted but not yet delivered are
// carried to the new session, connections already delivered drain in the old
// runtime. The listening socket never closes.
type Gate struct {
	ln       net.Listener
	addr     net.Addr
	log      *slog.Logger
	maxQueue int
	stopCh   chan struct{}
	accepted chan net.Conn
	carryCh  chan struct{}
	pumpWG   sync.WaitGroup

	mu        sync.Mutex
	cond      *sync.Cond
	cur       *Session
	carry     []net.Conn
	stopped   bool
	acceptErr error
}

// NewGate starts accepting from ln. ln must not be accepted from anywhere else.
func NewGate(ln net.Listener, opts GateOptions) (*Gate, error) {
	if ln == nil {
		return nil, errors.New("hotrestart: gate listener is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxQueue := opts.MaxSessionQueue
	if maxQueue <= 0 {
		maxQueue = defaultSessionQueue
	}
	g := &Gate{
		ln:       ln,
		addr:     ln.Addr(),
		log:      logger,
		maxQueue: maxQueue,
		stopCh:   make(chan struct{}),
		accepted: make(chan net.Conn, gateAcceptQueue),
		carryCh:  make(chan struct{}, 1),
	}
	g.cond = sync.NewCond(&g.mu)
	g.pumpWG.Add(2)
	go g.acceptLoop()
	go g.dispatchLoop()
	return g, nil
}

// Activate creates the session that receives new connections. It fails when a
// session is already active; use Swap to replace one.
func (g *Gate) Activate() (*Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return nil, ErrGateStopped
	}
	if g.cur != nil {
		return nil, ErrSessionActive
	}
	s := newSession(g, g.maxQueue)
	g.cur = s
	g.cond.Broadcast()
	return s, nil
}

// Swap atomically installs a new session in place of the current one. The old
// session stops receiving connections immediately; connections it had not yet
// handed to its runtime are transferred to the new session. The old session
// remains usable for draining connections already handed out.
func (g *Gate) Swap() (*Session, error) {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return nil, ErrGateStopped
	}
	old := g.cur
	s := newSession(g, g.maxQueue)
	g.cur = s
	g.mu.Unlock()
	g.cond.Broadcast()

	if old != nil {
		queued := old.shutdownAccepting()
		g.carryConns(queued)
	}
	return s, nil
}

// Revoke stops s from receiving connections. Connections accepted but not yet
// handed to s are carried to the next activated session.
func (g *Gate) Revoke(s *Session) {
	if s == nil {
		return
	}
	queued := s.shutdownAccepting()
	g.sessionClosed(s, queued)
}

// Current returns the session currently receiving connections, if any.
func (g *Gate) Current() *Session {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cur
}

// AcceptErr reports a fatal accept-loop error, if any.
func (g *Gate) AcceptErr() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.acceptErr
}

// Stop closes the listening socket, closes every undelivered connection and
// waits for the accept path to exit. It is idempotent.
func (g *Gate) Stop() error {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		g.pumpWG.Wait()
		return nil
	}
	g.stopped = true
	cur := g.cur
	g.cur = nil
	carry := g.carry
	g.carry = nil
	g.mu.Unlock()
	close(g.stopCh)
	g.cond.Broadcast()

	var queued []net.Conn
	if cur != nil {
		queued = cur.shutdownAccepting()
	}
	for _, c := range carry {
		_ = c.Close()
	}
	for _, c := range queued {
		_ = c.Close()
	}
	err := g.ln.Close()
	g.pumpWG.Wait()
drain:
	for {
		select {
		case c := <-g.accepted:
			_ = c.Close()
		default:
			break drain
		}
	}
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// acceptLoop is the only caller of ln.Accept.
func (g *Gate) acceptLoop() {
	defer g.pumpWG.Done()
	failures := 0
	for {
		conn, err := g.ln.Accept()
		if err != nil {
			if g.isStopped() {
				return
			}
			if errors.Is(err, net.ErrClosed) {
				g.recordAcceptErr(err)
				return
			}
			failures++
			if failures > maxAcceptFailures {
				g.recordAcceptErr(err)
				return
			}
			g.log.Debug("hotrestart: accept retry", "err", err, "failures", failures)
			select {
			case <-time.After(10 * time.Millisecond):
			case <-g.stopCh:
				return
			}
			continue
		}
		failures = 0
		select {
		case g.accepted <- conn:
		case <-g.stopCh:
			_ = conn.Close()
			return
		}
	}
}

// dispatchLoop hands accepted and carried connections to the current session.
// It is separate from acceptLoop so a swap can move carried connections even
// when the socket is idle.
func (g *Gate) dispatchLoop() {
	defer g.pumpWG.Done()
	for {
		if conn, ok := g.popCarry(); ok {
			if !g.deliver(conn) {
				return
			}
			continue
		}
		select {
		case conn := <-g.accepted:
			if !g.deliver(conn) {
				return
			}
		case <-g.carryCh:
		case <-g.stopCh:
			return
		}
	}
}

func (g *Gate) popCarry() (net.Conn, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.carry) == 0 {
		return nil, false
	}
	c := g.carry[0]
	g.carry = g.carry[1:]
	return c, true
}

// deliver hands conn to the current session, waiting across a handoff window
// when no session is active. It returns false when the gate stops.
func (g *Gate) deliver(conn net.Conn) bool {
	for {
		g.mu.Lock()
		for g.cur == nil && !g.stopped {
			g.cond.Wait()
		}
		if g.stopped {
			g.mu.Unlock()
			_ = conn.Close()
			return false
		}
		s := g.cur
		g.mu.Unlock()

		if s.offer(conn) {
			return true
		}

		// The session closed between selection and offer. Wait until the gate
		// publishes a different session (or stops), then retry.
		g.mu.Lock()
		for g.cur == s && !g.stopped {
			g.cond.Wait()
		}
		stopped := g.stopped
		g.mu.Unlock()
		if stopped {
			_ = conn.Close()
			return false
		}
	}
}

func (g *Gate) isStopped() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stopped
}

func (g *Gate) recordAcceptErr(err error) {
	g.mu.Lock()
	g.acceptErr = err
	g.mu.Unlock()
}

// sessionClosed clears g.cur if s is still current and carries queued
// connections to the next session.
func (g *Gate) sessionClosed(s *Session, queued []net.Conn) {
	g.mu.Lock()
	if g.cur == s {
		g.cur = nil
	}
	g.carry = append(g.carry, queued...)
	g.mu.Unlock()
	g.cond.Broadcast()
	g.signalCarry()
}

func (g *Gate) carryConns(conns []net.Conn) {
	if len(conns) == 0 {
		return
	}
	g.mu.Lock()
	g.carry = append(g.carry, conns...)
	g.mu.Unlock()
	g.signalCarry()
}

func (g *Gate) signalCarry() {
	select {
	case g.carryCh <- struct{}{}:
	default:
	}
}

// Session is one runtime's view of the shared listener. It implements
// net.Listener. Accepted connections are tracked until closed; explicit
// request tracking is available through Begin.
type Session struct {
	gate      *Gate
	startedAt time.Time
	maxQueue  int

	mu        sync.Mutex
	queueCond *sync.Cond
	closed    bool
	queue     []net.Conn
	active    map[*trackedConn]struct{}
	requests  int

	wake      chan struct{}
	done      chan struct{}
	drained   chan struct{}
	drainOnce sync.Once
}

func newSession(g *Gate, maxQueue int) *Session {
	s := &Session{
		gate:      g,
		startedAt: time.Now(),
		maxQueue:  maxQueue,
		active:    make(map[*trackedConn]struct{}),
		wake:      make(chan struct{}, 1),
		done:      make(chan struct{}),
		drained:   make(chan struct{}),
	}
	s.queueCond = sync.NewCond(&s.mu)
	return s
}

var _ net.Listener = (*Session)(nil)

// SessionOf returns the session behind ln when ln came from a Gate. It lets a
// runtime recover the request-tracking hooks from the net.Listener it was
// given.
func SessionOf(ln net.Listener) (*Session, bool) {
	s, ok := ln.(*Session)
	return s, ok
}

// Addr returns the shared listening address. It remains valid after the gate
// stops serving.
func (s *Session) Addr() net.Addr { return s.gate.addr }

// Accept returns the next connection delivered to this session.
func (s *Session) Accept() (net.Conn, error) {
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			c := s.queue[0]
			s.queue = s.queue[1:]
			s.queueCond.Broadcast()
			tc := &trackedConn{Conn: c, session: s}
			s.active[tc] = struct{}{}
			s.mu.Unlock()
			return tc, nil
		}
		if s.closed {
			s.mu.Unlock()
			return nil, net.ErrClosed
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.done:
		}
	}
}

// Close stops the session from accepting new connections. It does not close
// the shared listening socket or the gate. Connections already accepted are
// left to the runtime; undelivered ones are carried to the successor.
func (s *Session) Close() error {
	queued := s.shutdownAccepting()
	s.gate.sessionClosed(s, queued)
	return nil
}

func (s *Session) shutdownAccepting() []net.Conn {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	queued := s.queue
	s.queue = nil
	s.queueCond.Broadcast()
	s.mu.Unlock()
	close(s.done)
	s.maybeDrained()
	return queued
}

// offer queues a connection for Accept. It applies backpressure when the queue
// is full and returns false when the session has stopped accepting.
func (s *Session) offer(c net.Conn) bool {
	s.mu.Lock()
	for !s.closed && len(s.queue) >= s.maxQueue {
		s.queueCond.Wait()
	}
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.queue = append(s.queue, c)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

func (s *Session) release(c *trackedConn) {
	s.mu.Lock()
	delete(s.active, c)
	s.mu.Unlock()
	s.maybeDrained()
}

// Begin records one in-flight request. The returned function must be called
// exactly once (a defer is the normal use). Draining waits for all requests to
// finish.
func (s *Session) Begin() func() {
	s.mu.Lock()
	s.requests++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.requests--
			s.mu.Unlock()
			s.maybeDrained()
		})
	}
}

// InFlight reports the number of requests currently counted by Begin.
func (s *Session) InFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

// ActiveConns reports the number of accepted connections not yet closed.
func (s *Session) ActiveConns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active)
}

// Connections returns the remote addresses of accepted connections that are
// still open, sorted for deterministic diagnostics.
func (s *Session) Connections() []string {
	s.mu.Lock()
	addrs := make([]string, 0, len(s.active))
	for c := range s.active {
		addrs = append(addrs, c.RemoteAddr().String())
	}
	s.mu.Unlock()
	sort.Strings(addrs)
	return addrs
}

func (s *Session) maybeDrained() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed && len(s.queue) == 0 && len(s.active) == 0 && s.requests == 0 {
		s.drainOnce.Do(func() { close(s.drained) })
	}
}

// WaitIdle waits until the session no longer accepts, every accepted
// connection is closed and every Begin/Done pair has completed, or ctx ends.
func (s *Session) WaitIdle(ctx context.Context) error {
	s.maybeDrained()
	select {
	case <-s.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Drain stops accepting and waits for the in-flight work bounded by ctx.
func (s *Session) Drain(ctx context.Context) error {
	_ = s.Close()
	return s.WaitIdle(ctx)
}

// ForceClose closes every connection still tracked by the session. Use it only
// after the drain deadline; it is the hard stop.
func (s *Session) ForceClose() {
	s.mu.Lock()
	conns := make([]*trackedConn, 0, len(s.active))
	for c := range s.active {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

// SessionSnapshot is a point-in-time view of a session.
type SessionSnapshot struct {
	Accepting   bool
	Draining    bool
	Queued      int
	ActiveConns int
	InFlight    int
	StartedAt   time.Time
}

// Snapshot returns the current session state.
func (s *Session) Snapshot() SessionSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SessionSnapshot{
		Accepting:   !s.closed,
		Draining:    s.closed,
		Queued:      len(s.queue),
		ActiveConns: len(s.active),
		InFlight:    s.requests,
		StartedAt:   s.startedAt,
	}
}

// trackedConn counts one accepted connection until it is closed.
type trackedConn struct {
	net.Conn
	session *Session
	once    sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.session.release(c) })
	return err
}
