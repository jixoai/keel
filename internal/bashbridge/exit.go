package bashbridge

import (
	"github.com/ewhauser/gbash/commands"
)

// ExitStatus returns the shell-visible exit status for a command that ran and
// produced no diagnostic text. The sandbox host-command bridge uses it so an
// out-of-process host executable's exit code propagates through gbash instead
// of collapsing to a generic command failure.
func ExitStatus(code int) error {
	return &commands.ExitError{Code: code}
}

// ExitLine is ExitStatus with one stderr diagnostic line. gbash prints the
// diagnostic when the status is nonzero (the same shape builtin commands use).
func ExitLine(code int, message string) error {
	return &commands.ExitError{
		Code: code,
		Err:  commands.Diagnosticf("%s", message),
	}
}
