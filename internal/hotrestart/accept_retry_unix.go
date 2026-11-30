//go:build linux || darwin

package hotrestart

import (
	"errors"
	"net"

	"golang.org/x/sys/unix"
)

// isTransientAcceptError reports accept failures that should be retried with
// backoff: resource exhaustion and aborted connections, not a closed or
// misconfigured listener.
func isTransientAcceptError(err error) bool {
	if errors.Is(err, unix.ECONNABORTED) ||
		errors.Is(err, unix.EMFILE) ||
		errors.Is(err, unix.ENFILE) ||
		errors.Is(err, unix.ENOBUFS) ||
		errors.Is(err, unix.ENOMEM) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
