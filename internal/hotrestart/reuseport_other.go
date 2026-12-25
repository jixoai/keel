//go:build !linux && !darwin

package hotrestart

import "net"

// listenTCP has no SO_REUSEPORT escape hatch on this platform.
func listenTCP(addr string, reusePort bool) (net.Listener, error) {
	if reusePort {
		return nil, ErrReusePortUnsupported
	}
	return net.Listen("tcp", addr)
}
