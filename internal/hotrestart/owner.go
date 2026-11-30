package hotrestart

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Default deadlines used when a configuration leaves them zero.
const (
	DefaultHandshakeTimeout = 5 * time.Second
	DefaultDrainTimeout     = 10 * time.Second
	DefaultRebindInterval   = 25 * time.Millisecond
)

// Owner holds the one TCP listener the daemon binds for a project. It is the
// only object that calls listen for that address: in-process restarts swap the
// runtime behind the same socket, and cross-process handoffs transfer the
// socket descriptor.
//
// Owner does not serve. Use NewGate for serving, and ControlServer for
// cross-process handoff. An Owner is safe for concurrent use.
type Owner struct {
	id      string
	ln      *net.TCPListener
	addr    net.Addr
	addrStr string
	closed  atomic.Bool
	once    sync.Once
	closeEr error
	handoff atomic.Int64
}

// BindOption customizes Bind.
type BindOption func(*bindOptions)

type bindOptions struct {
	id        string
	reusePort bool
}

// WithListenerID sets the stable id the successor presents during handoff. It
// defaults to the bound address. The id is not a secret; the control token is.
func WithListenerID(id string) BindOption {
	return func(o *bindOptions) { o.id = id }
}

// WithReusePort asks the kernel for SO_REUSEPORT on the bound socket. This is
// only an escape hatch for platforms that support it; it does not replace the
// normal one-bind handoff.
func WithReusePort() BindOption {
	return func(o *bindOptions) { o.reusePort = true }
}

// Bind binds addr once and records its stable listener id.
func Bind(addr string, opts ...BindOption) (*Owner, error) {
	if addr == "" {
		return nil, errors.New("hotrestart: bind address is required")
	}
	var cfg bindOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	ln, err := listenTCP(addr, cfg.reusePort)
	if err != nil {
		return nil, fmt.Errorf("hotrestart: bind %s: %w", addr, err)
	}
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		_ = ln.Close()
		return nil, fmt.Errorf("hotrestart: bind %s: listener is %T, want *net.TCPListener", addr, ln)
	}
	id := cfg.id
	if id == "" {
		id = tcp.Addr().String()
	}
	if err := validateListenerID(id); err != nil {
		_ = tcp.Close()
		return nil, err
	}
	return &Owner{id: id, ln: tcp, addr: tcp.Addr(), addrStr: tcp.Addr().String()}, nil
}

// ID returns the listener id successors present during handoff.
func (o *Owner) ID() string { return o.id }

// Addr returns the bound address. It is stable across restarts, including after
// the socket closes.
func (o *Owner) Addr() net.Addr { return o.addr }

// AddrString returns the bound address as host:port.
func (o *Owner) AddrString() string { return o.addrStr }

// Listener returns the bound TCP listener. Exactly one component may call
// Accept: normally the Gate. After a successful cross-process handoff the
// daemon must not accept from it again.
func (o *Owner) Listener() net.Listener { return o.ln }

// HandoffCount reports how many times the descriptor was successfully sent to
// a successor process.
func (o *Owner) HandoffCount() int64 { return o.handoff.Load() }

func (o *Owner) recordHandoff() { o.handoff.Add(1) }

func (o *Owner) isClosed() bool { return o.closed.Load() }

// tcpListener returns the listener unless the Owner is closed. The raw
// descriptor is fetched through SyscallConn while holding no package lock: the
// kernel duplicates the descriptor during sendmsg, so a concurrent Close results
// in a syscall error, never a dangling descriptor in the successor.
func (o *Owner) tcpListener() *net.TCPListener {
	if o.closed.Load() {
		return nil
	}
	return o.ln
}

// Close closes the bound socket. It is idempotent and must be called when the
// daemon stops serving the project for good.
func (o *Owner) Close() error {
	o.once.Do(func() {
		o.closed.Store(true)
		o.closeEr = o.ln.Close()
	})
	if errors.Is(o.closeEr, net.ErrClosed) {
		return nil
	}
	return o.closeEr
}
