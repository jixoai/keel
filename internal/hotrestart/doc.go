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
// new session, then asks the old runtime to drain through the optional
// [Drainer] interface and waits for [Session.WaitIdle] until the configured
// deadline. At the deadline it force-closes the remaining connections and
// reports TimedOut. A connection accepted before the swap is always served by
// exactly one runtime: there is no second bind and no shared-accept race.
//
// # Cross-process sequence
//
// The daemon owns the listener. Before requesting a handoff it must ensure the
// old accept loop is no longer calling Accept (revoke the old [Session] on Unix;
// drain it on Windows). Then:
//
//	ctl, _ := NewControlServer(owner, ControlConfig{SocketPath: sock, Token: tok})
//	go ctl.Serve(ctx)
//	cmd := exec.Command(binary, "serve")
//	cmd.Env = append(os.Environ(), ctl.ChildEnv()...)
//
// and in the successor:
//
//	ln, err := AcquireFromEnv(ctx)
//
// On Unix the daemon should revoke the old session before the successor starts
// accepting: two processes accepting from the same socket split incoming
// connections. The old runtime may keep serving its already-accepted
// connections while the successor takes new ones.
package hotrestart
