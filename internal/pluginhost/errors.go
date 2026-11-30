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
)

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
