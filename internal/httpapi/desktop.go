// Desktop exit request: the tray client's explicit "quit the product" signal.
//
// A packaged desktop app is a two-process product: `keel start` is the host
// (server, storage, worker, supervisor) and the NSH client is a child with the
// tray. Quitting the tray client only ends that child, which is the orphan
// host reported in issue #75. The client therefore asks the host to exit before
// it quits itself:
//
//	POST /v1/runtime/shutdown
//	X-Keel-Desktop-Token: <per-launch random token>
//
// Authority is the token, not a session: the route is wired only by the
// desktop launcher, the token lives in this launch's environment (never in the
// URL, never on disk), and the request must arrive over a loopback peer. A
// deployment without a desktop (serve/daemon) does not configure DesktopExit
// and the route answers 503; bad or missing tokens get 401 and no teardown.
//
// The route stays reachable while draining and is exempt from the session
// edge in every auth mode: the shutdown state machine is idempotent, so a quit
// request that races the teardown is a harmless duplicate, and the native
// client is a child process rather than a signed-in account.
package httpapi

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strings"
)

// DesktopTokenHeader carries the per-launch exit token. A header (not a query
// parameter) keeps it out of access logs, browser history and Referer.
const DesktopTokenHeader = "X-Keel-Desktop-Token"

// DesktopExit is the desktop launcher's exit seam. Request must be idempotent
// and must return before the host process ends.
type DesktopExit struct {
	// Token is the per-launch capability the native client presents.
	Token string
	// Request starts the ordered desktop exit; source is the trigger label
	// ("native-request"). Nil means the route is not wired.
	Request func(source string)
}

// desktopExitSource is the trigger label the native client's request carries
// into the host log.
const desktopExitSource = "native-request"

// registerDesktopExit registers the desktop exit route. It is always
// registered so the route matrix stays stable; a deployment without
// DesktopExit answers 503.
func (s *Server) registerDesktopExit() {
	s.mux.HandleFunc("POST /v1/runtime/shutdown", s.runtimeShutdown)
}

// runtimeShutdown accepts the tray client's exit request. It answers 202 before
// the teardown starts, so the client can quit without waiting for the host.
func (s *Server) runtimeShutdown(w http.ResponseWriter, r *http.Request) {
	exit := s.cfg.DesktopExit
	if exit == nil || exit.Request == nil || exit.Token == "" {
		writeErr(w, http.StatusServiceUnavailable, errors.New("desktop exit is not available: this process was not started by the desktop launcher"))
		return
	}
	// A DNS-rebound page or a proxied connection must never reach the exit
	// seam, even with a leaked token: the authority is loopback + token.
	if !loopbackPeer(r) {
		writeErr(w, http.StatusForbidden, errors.New("the desktop exit route is loopback-only"))
		return
	}
	token := strings.TrimSpace(r.Header.Get(DesktopTokenHeader))
	if subtle.ConstantTimeCompare([]byte(token), []byte(exit.Token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Keel-Desktop realm="desktop-exit"`)
		writeErr(w, http.StatusUnauthorized, errors.New("invalid desktop exit token"))
		return
	}
	if s.cfg.Logger != nil {
		s.cfg.Logger.Info("desktop exit requested", "source", desktopExitSource, "remote", r.RemoteAddr)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "shutting-down"})
	// Start after the response is committed: the accept is the client's fact,
	// and the teardown must not be able to turn it into a dropped connection.
	exit.Request(desktopExitSource)
}

// loopbackPeer reports whether the transport peer is loopback. The Host header
// is not consulted: this route never serves browser content, so only the peer
// address decides (a proxied connection presents a non-loopback peer).
func loopbackPeer(r *http.Request) bool {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
