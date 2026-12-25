package deploymentconfig

import (
	"errors"
	"fmt"
)

// ErrInvalidPath reports an empty, ambiguous or otherwise unusable path
// value. Relative paths themselves are not sandboxed: they may contain ".."
// and point at sibling directories.
var ErrInvalidPath = errors.New("deploymentconfig: invalid path")

// Error is one configuration failure tied to a source file and key. It never
// carries a secret value.
type Error struct {
	File string
	Key  string
	Msg  string
	Err  error
}

// Error implements error.
func (e *Error) Error() string {
	message := "deploymentconfig"
	if e.File != "" {
		message += ": " + e.File
	}
	if e.Key != "" {
		message += ": " + e.Key
	}
	if e.Msg != "" {
		message += ": " + e.Msg
	}
	return message
}

// Unwrap exposes the underlying parse/decode error.
func (e *Error) Unwrap() error { return e.Err }

// PathError is a typed path-resolution failure.
type PathError struct {
	File   string
	Key    string
	Value  string
	Base   string
	Reason string
	Err    error
}

// Error implements error.
func (e *PathError) Error() string {
	message := "deploymentconfig"
	if e.File != "" {
		message += ": " + e.File
	}
	if e.Key != "" {
		message += ": " + e.Key
	}
	message += fmt.Sprintf(": path %q is invalid", e.Value)
	if e.Reason != "" {
		message += ": " + e.Reason
	}
	if e.Base != "" {
		message += fmt.Sprintf(" (relative paths resolve against %q)", e.Base)
	}
	return message
}

// Unwrap returns ErrInvalidPath so callers can use errors.Is.
func (e *PathError) Unwrap() error { return e.Err }

// SecretError reports a missing or empty secret-bearing environment variable.
// It names the variable and the config key, never a value.
type SecretError struct {
	File string
	Key  string
	Env  string
}

// Error implements error.
func (e *SecretError) Error() string {
	message := "deploymentconfig"
	if e.File != "" {
		message += ": " + e.File
	}
	if e.Key != "" {
		message += ": " + e.Key
	}
	return message + fmt.Sprintf(": environment variable %q is not set or is empty", e.Env)
}
