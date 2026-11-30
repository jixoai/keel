//go:build !windows

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
)

// removeSocketIfStale removes a Unix socket only when no process accepts on it.
// A live socket is never unlinked: another plugin process may own it.
func removeSocketIfStale(socket string) error {
	conn, err := net.DialTimeout("unix", socket, 200*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("%w: %s", ErrEndpointLive, socket)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var operation *net.OpError
	if errors.As(err, &operation) && (errors.Is(operation.Err, syscall.ECONNREFUSED) || errors.Is(operation.Err, syscall.ENOENT)) {
		if removeErr := os.Remove(socket); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("pluginhost: remove stale unix socket: %w", removeErr)
		}
		return nil
	}
	return fmt.Errorf("pluginhost: cannot prove unix socket %s is stale: %w", socket, err)
}
