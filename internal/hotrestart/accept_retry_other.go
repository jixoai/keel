//go:build !linux && !darwin

package hotrestart

import (
	"errors"
	"net"
)

// isTransientAcceptError reports accept failures that should be retried with
// backoff. This platform only distinguishes timeouts; resource errors surface
// as fatal instead of being retried forever.
func isTransientAcceptError(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
