package deploymentconfig

import (
	"errors"
	"fmt"
)

// ErrPathEscape reports a relative path that resolves outside the directory
// of the file that declared it. Absolute paths are always allowed.
var ErrPathEscape = errors.New("deploymentconfig: path escapes its declaring directory")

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

// PathError is a typed path-origin failure.
type PathError struct {
	File  string
	Key   string
	Value string
	Base  string
	Err   error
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
	message += fmt.Sprintf(": path %q escapes its declaring directory %q", e.Value, e.Base)
	return message
}

// Unwrap returns ErrPathEscape so callers can use errors.Is.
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
