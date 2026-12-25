//go:build !linux && !darwin

package hotrestart

import (
	"context"
	"fmt"
	"net"
	"os"
)

// listenControl uses an ephemeral loopback TCP address on platforms without
// Unix descriptor passing. The handshake token is the only credential; the
// listener is never exposed beyond 127.0.0.1.
func listenControl(_ string, _ os.FileMode) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("hotrestart: listen control channel: %w", err)
	}
	return ln, ln.Addr().String(), nil
}

func dialControl(ctx context.Context, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", address)
}
