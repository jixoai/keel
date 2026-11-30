package hotrestart

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
)

// HTTPRuntime adapts an *http.Server to the hot-restart contracts.
//
// net/http has no "close idle server connections without shutting down" method.
// HTTPRuntime therefore tracks ConnState transitions: Quiesce disables
// keep-alives and closes only connections already in StateIdle. Connections in
// StateNew (accepted, request not yet read) and StateActive (request being read
// or served) are left alone; the coordinator waits for them to finish before
// calling Drain (Shutdown). This avoids Shutdown's behavior of returning a
// connection without serving a request whose headers arrive after inShutdown is
// set.
type HTTPRuntime struct {
	Server *http.Server

	mu        sync.Mutex
	states    map[net.Conn]http.ConnState
	quiescing bool
	hooked    bool
	prevHook  func(net.Conn, http.ConnState)
}

var (
	_ Runtime  = (*HTTPRuntime)(nil)
	_ Quiescer = (*HTTPRuntime)(nil)
	_ Drainer  = (*HTTPRuntime)(nil)
)

// Serve serves ln until the session is revoked or ctx ends.
func (r *HTTPRuntime) Serve(_ context.Context, ln net.Listener) error {
	r.installHook()
	err := r.Server.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Quiesce stops new requests on existing connections and closes connections
// that are currently idle. Accepted-but-unread connections are kept so their
// first request still reaches a handler.
func (r *HTTPRuntime) Quiesce() {
	r.mu.Lock()
	r.quiescing = true
	r.mu.Unlock()
	r.Server.SetKeepAlivesEnabled(false)

	r.mu.Lock()
	idle := make([]net.Conn, 0, len(r.states))
	for c, state := range r.states {
		if state == http.StateIdle {
			idle = append(idle, c)
		}
	}
	r.mu.Unlock()
	for _, c := range idle {
		_ = c.Close()
	}
}

// Drain shuts the server down. It must be called after Quiesce and WaitIdle in
// the coordinator's two-phase drain.
func (r *HTTPRuntime) Drain(ctx context.Context) error {
	return r.Server.Shutdown(ctx)
}

// Close immediately closes listeners and connections.
func (r *HTTPRuntime) Close() error {
	return r.Server.Close()
}

func (r *HTTPRuntime) installHook() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hooked {
		return
	}
	r.hooked = true
	if r.states == nil {
		r.states = make(map[net.Conn]http.ConnState)
	}
	r.prevHook = r.Server.ConnState
	r.Server.ConnState = func(c net.Conn, state http.ConnState) {
		r.track(c, state)
		if r.prevHook != nil {
			r.prevHook(c, state)
		}
	}
}

func (r *HTTPRuntime) track(c net.Conn, state http.ConnState) {
	r.mu.Lock()
	switch state {
	case http.StateClosed, http.StateHijacked:
		delete(r.states, c)
	default:
		r.states[c] = state
	}
	closeNow := state == http.StateIdle && r.quiescing
	r.mu.Unlock()
	if closeNow {
		_ = c.Close()
	}
}
