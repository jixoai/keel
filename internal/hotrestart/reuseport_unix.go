//go:build linux || darwin

package hotrestart

import (
	"context"
	"net"
	"syscall"
)

// listenTCP optionally sets SO_REUSEPORT. The normal handoff never rebinds, so
// this is only for deployments that explicitly choose a shared-accept socket.
func listenTCP(addr string, reusePort bool) (net.Listener, error) {
	if !reusePort {
		return net.Listen("tcp", addr)
	}
	lc := net.ListenConfig{
		Control: func(_, _ string, rc syscall.RawConn) error {
			var sockErr error
			if err := rc.Control(func(fd uintptr) {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEPORT, 1)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.Listen(context.Background(), "tcp", addr)
}
