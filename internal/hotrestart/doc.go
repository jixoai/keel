// Package hotrestart implements kernel-only listener handoff and the drain
// contract behind a Keel kernel restart.
//
// The package deliberately owns no HTTP, no store and no run state. It owns one
// thing: a TCP listener that is bound exactly once by the daemon and moves
// between kernel runtimes without a second bind.
//
// # Contract
//
// The daemon binds the project listener once with [Bind]. It never binds the
// same address again on restart. A listener moves through two mechanisms:
//
//   - In-process restart: [Gate] is the single accept loop. It dispatches every
//     accepted connection to the current [Session]. A restart swaps the session
//     ([Coordinator.Restart]): the old session stops receiving new connections,
//     the new session takes over immediately, and the old runtime drains its
//     already-accepted connections within a bounded deadline. The listening
//     socket never closes.
//   - Cross-process restart: on Unix the daemon hands the listening socket
//     descriptor to the successor over a Unix domain socket using SCM_RIGHTS
//     ([ControlServer] and [Acquire]). The successor reconstructs a
//     net.Listener from the received descriptor; it never binds. The control
//     channel is authenticated by a random token.
//
// # Platform support
//
// Linux and macOS use descriptor passing (SCM_RIGHTS). Windows has no Unix
// equivalent for socket descriptor passing and no portable SO_REUSEPORT, so it
// uses a documented bounded handoff: the daemon replies "rebind", closes its
// listener, and the successor retries net.Listen on the same address until the
// handoff timeout. During that window new connections are refused; the window
// is bounded by the caller's Acquire timeout and must be recorded per platform
// (see [Strategy] and [ListenerFDSupported]).
//
// # Draining
//
// A runtime gets a [Session] implementing net.Listener. Every accepted
// connection is tracked by the session; runtimes that process requests rather
// than connections can wrap each request with [Session.Begin] (recover the
// session from the listener with [SessionOf]):
//
//	if sess, ok := hotrestart.SessionOf(ln); ok {
//		done := sess.Begin()
//		defer done()
//	}
//
// [Coordinator.Restart] revokes the old session (no new connections), starts the
// new session, then drains the old runtime in two phases:
//
//  1. If the runtime implements [Quiescer], Quiesce stops keep-alives and closes
//     only idle connections. The coordinator waits for [Session.WaitIdle] until
//     the configured deadline, so a request whose bytes are already being read
//     still reaches its handler. [HTTPRuntime] implements this without entering
//     http.Server's shutdown state.
//  2. Only when the session is idle does the coordinator call [Drainer].Drain
//     (http.Server.Shutdown), which can no longer reject accepted work.
//
// A runtime without Quiescer falls back to Drain-then-wait. At the deadline the
// coordinator force-closes remaining connections and reports TimedOut: an
// incomplete request or a long-lived stream can be cut, but no request that was
// fully accepted and served before the deadline is silently discarded. A
// connection accepted before the swap is always served by exactly one runtime:
// there is no second bind and no shared-accept race. The one inherent race is a
// keep-alive connection that goes idle exactly as it is closed; HTTP clients
// retry idempotent requests on a closed idle connection.
//
// # Cross-process sequence
//
// The daemon owns the listener. Before requesting a handoff it must stop the old
// accept loop without closing the socket: [Gate.Detach] pauses the acceptor,
// settles connections already accepted into the current session, and leaves the
// descriptor available. Then:
//
//	if err := gate.Detach(ctx); err != nil { ... }
//	ctl, _ := NewControlServer(owner, ControlConfig{SocketPath: sock, Token: tok})
//	go ctl.Serve(ctx)
//	cmd := exec.Command(binary, "serve")
//	cmd.Env = append(os.Environ(), ctl.ChildEnv()...)
//
// and in the successor:
//
//	owner, err := AdoptFromEnv(ctx) // or ln, err := AcquireFromEnv(ctx)
//
// Do not call Gate.Stop between Detach and the handoff: the successor needs the
// descriptor. On Unix the old runtime keeps serving connections accepted before
// Detach while the successor accepts new ones. On fallback platforms the daemon
// closes its listener and the successor rebinds within its Acquire timeout.
// Handshake tokens are one-shot: every successful handoff rotates the token, so
// a second successor replaying the old token is rejected.
package hotrestart
