package pluginhost

import (
	"errors"
	"fmt"
)

// Errors callers match with errors.Is.
var (
	// ErrOutcomeUnknown means a request was sent but its completion could not
	// be established (disconnect, timeout, a plugin crash, or an explicit
	// unknown reply). The caller must resolve by idempotency key or retry with
	// the same key; the host never converts this into success.
	ErrOutcomeUnknown = errors.New("pluginhost: outcome unknown")
	// ErrHandshake marks a refused handshake: protocol, authentication, id,
	// version or capability mismatch.
	ErrHandshake = errors.New("pluginhost: handshake rejected")
	// ErrUnavailable means the supervisor has no usable plugin process.
	ErrUnavailable = errors.New("pluginhost: plugin is unavailable")
	// ErrClosed means the client/supervisor was closed.
	ErrClosed = errors.New("pluginhost: plugin client is closed")
	// ErrAlreadyRunning means another live process already serves this plugin
	// in the state directory.
	ErrAlreadyRunning = errors.New("pluginhost: plugin process is already running")
	// ErrExistingProcess means an endpoint accepted a connection but did not
	// complete a matching handshake. Spawning a second process could duplicate
	// side effects, so Start refuses instead.
	ErrExistingProcess = errors.New("pluginhost: an existing plugin process did not match the manifest")
	// ErrFrameTooLarge means one protocol frame exceeded MaxFrameBytes.
	ErrFrameTooLarge = errors.New("pluginhost: frame exceeds the protocol limit")
	// ErrProtocol means a peer sent a frame this side cannot interpret.
	ErrProtocol = errors.New("pluginhost: protocol violation")
	// ErrAlreadyStarted means Start was called on a supervisor that was
	// already started (or stopped); a Supervisor is one lifecycle.
	ErrAlreadyStarted = errors.New("pluginhost: supervisor was already started")
	// ErrAbort is returned by a Handler that cannot truthfully classify the
	// outcome. The server closes the connection without a reply, so the host
	// reports ErrOutcomeUnknown instead of a false success or a false failure.
	ErrAbort = errors.New("pluginhost: handler aborted the connection without an outcome")
	// ErrIdempotencyConflict means a key was reused for a different method or
	// params. The stored outcome belongs to a different call and is never
	// replayed as success.
	ErrIdempotencyConflict = errors.New("pluginhost: idempotency key belongs to a different call")
	// ErrLocked means another owner holds the plugin state-directory lock.
	ErrLocked = errors.New("pluginhost: plugin state directory is locked")
	// ErrOwnershipLost means the lock file was removed or replaced while this
	// supervisor believed it owned the plugin state directory. Destructive
	// cleanup is refused.
	ErrOwnershipLost = errors.New("pluginhost: plugin state directory ownership was lost")
	// ErrEndpointLive means a stale-looking Unix socket is in fact accepting
	// connections; it is never unlinked.
	ErrEndpointLive = errors.New("pluginhost: endpoint is already live")
	// ErrInvalidOutput rejects a process-plugin Output that is not a durable
	// regular file. An anonymous pipe would let a kernel exit deliver EPIPE to
	// the surviving plugin.
	ErrInvalidOutput = errors.New("pluginhost: process plugin output must be a durable regular file")
	// ErrUnsafeStateDir rejects a symlinked or group/world-accessible plugin
	// state directory.
	ErrUnsafeStateDir = errors.New("pluginhost: plugin state directory is not private")
	// ErrInvalidExecutable rejects a process-plugin executable that is not an
	// absolute, existing, executable regular file.
	ErrInvalidExecutable = errors.New("pluginhost: plugin executable is not a runnable absolute file")
	// ErrProcessAlive means Stop could not prove the attached plugin process
	// died. The PID/endpoint are retained and the ownership lock is released so
	// a new owner can Attach and kill by PID.
	ErrProcessAlive = errors.New("pluginhost: plugin process is still alive")
	// ErrDetached means Stop was called after Detach; Detach is a handoff, not
	// a stop, and the caller no longer owns the process.
	ErrDetached = errors.New("pluginhost: supervisor was detached")
	// ErrExecutableChanged means the executable bytes changed between
	// validation and launch (a TOCTOU check).
	ErrExecutableChanged = errors.New("pluginhost: plugin executable changed since validation")
)

// IdempotencyConflictError carries the key and the conflicting call identity.
type IdempotencyConflictError struct {
	Key          string
	Method       string
	StoredMethod string
	Reason       string
}

func (e *IdempotencyConflictError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("pluginhost: idempotency key %q conflict: %s", e.Key, e.Reason)
	}
	return fmt.Sprintf("pluginhost: idempotency key %q belongs to method %q, not %q", e.Key, e.StoredMethod, e.Method)
}

// Is lets errors.Is(err, ErrIdempotencyConflict) succeed.
func (e *IdempotencyConflictError) Is(target error) bool { return target == ErrIdempotencyConflict }

// HandshakeError describes the first field that did not match.
type HandshakeError struct {
	Field  string
	Want   string
	Got    string
	Reason string
}

func (e *HandshakeError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("pluginhost: handshake rejected (%s): %s", e.Field, e.Reason)
	}
	return fmt.Sprintf("pluginhost: handshake rejected (%s): want %q, got %q", e.Field, e.Want, e.Got)
}

// Is lets errors.Is(err, ErrHandshake) succeed.
func (e *HandshakeError) Is(target error) bool { return target == ErrHandshake }

// UnknownOutcomeError carries the request identity a caller needs to reconcile
// or retry the same idempotency key.
type UnknownOutcomeError struct {
	Method    string
	RequestID string
	Key       string
	Reason    string
	cause     error
}

func (e *UnknownOutcomeError) Error() string {
	message := fmt.Sprintf("pluginhost: call %q (request %s, key %s) has an unknown outcome", e.Method, e.RequestID, e.Key)
	if e.Reason != "" {
		message += ": " + e.Reason
	}
	return message
}

// Unwrap exposes the transport cause (for example context.DeadlineExceeded).
func (e *UnknownOutcomeError) Unwrap() error { return e.cause }

// Is lets errors.Is(err, ErrOutcomeUnknown) succeed even through wrapping.
func (e *UnknownOutcomeError) Is(target error) bool { return target == ErrOutcomeUnknown }

// PluginError is a completed, known failure returned by the plugin handler.
// Unlike UnknownOutcomeError it means the plugin classified the call as failed.
type PluginError struct {
	Method  string
	Message string
}

func (e *PluginError) Error() string {
	return fmt.Sprintf("pluginhost: %s failed: %s", e.Method, e.Message)
}

func unknownOutcome(method, requestID, key, reason string, cause error) error {
	return &UnknownOutcomeError{Method: method, RequestID: requestID, Key: key, Reason: reason, cause: cause}
}
