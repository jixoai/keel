//go:build linux || darwin

package hotrestart

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
)

// unixControlPathMax keeps the control socket under the kernel's sun_path
// limit (104 bytes on macOS, 108 on Linux). Leave room for the NUL byte.
const unixControlPathMax = 100

// listenControl creates the Unix domain control socket.
func listenControl(socketPath string, mode os.FileMode) (net.Listener, string, error) {
	if socketPath == "" {
		return nil, "", errors.New("hotrestart: control socket path is required on this platform")
	}
	if len(socketPath) > unixControlPathMax {
		return nil, "", fmt.Errorf("hotrestart: control socket path is %d bytes, limit is %d", len(socketPath), unixControlPathMax)
	}
	if fi, err := os.Lstat(socketPath); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, "", fmt.Errorf("hotrestart: %s exists and is not a socket", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, "", fmt.Errorf("hotrestart: remove stale control socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("hotrestart: inspect control socket: %w", err)
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, "", fmt.Errorf("hotrestart: listen control socket: %w", err)
	}
	if err := os.Chmod(socketPath, mode); err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, "", fmt.Errorf("hotrestart: chmod control socket: %w", err)
	}
	return &cleanupUnixListener{Listener: ln, path: socketPath}, socketPath, nil
}

func dialControl(ctx context.Context, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", address)
}

// cleanupUnixListener removes the socket file when closed.
type cleanupUnixListener struct {
	net.Listener
	path string
	once sync.Once
}

func (l *cleanupUnixListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { _ = os.Remove(l.path) })
	return err
}
