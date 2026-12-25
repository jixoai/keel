package sandbox

import (
	"errors"
	"fmt"
)

// Code is the typed error vocabulary of the sandbox capability. Tool and HTTP
// callers map it to their own error documents; the model sees it unchanged.
type Code string

// Error codes.
const (
	CodeInvalid           Code = "sandbox_invalid"
	CodeNotFound          Code = "sandbox_not_found"
	CodeConflict          Code = "sandbox_conflict"
	CodeScopeMissing      Code = "sandbox_scope_missing"
	CodeNotOwner          Code = "sandbox_not_owner"
	CodeDenied            Code = "sandbox_denied"
	CodeQuotaExceeded     Code = "sandbox_quota_exceeded"
	CodeTimeout           Code = "sandbox_timeout"
	CodeNotWired          Code = "sandbox_not_wired"
	CodeHostRootDenied    Code = "sandbox_host_root_denied"
	CodeHostCommandDenied Code = "sandbox_host_command_denied"
	CodeUnsupported       Code = "sandbox_unsupported"
	// CodeNotApproved is the refusal for a loosening update, or for deleting or
	// recreating a definition with protected rules, without an approval: the
	// owner cannot raise its own permissions by rewriting, removing or replacing
	// the definition.
	CodeNotApproved Code = "sandbox_not_approved"
	// CodeProtectionUnavailable is the fail-closed refusal when the tenant's
	// host-protection set cannot be evaluated (a definition carrying a protected
	// rule cannot be read or is malformed). The run never proceeds without its
	// inherited protections.
	CodeProtectionUnavailable Code = "sandbox_protection_unavailable"
)

// Denial codes are the per-request reasons a run reports. They are stable
// machine vocabulary, not prose.
const (
	DenialCommandNotInView    = "command_not_in_view"
	DenialReadOnlyMount       = "read_only_mount"
	DenialFileRule            = "file_rule_denied"
	DenialOutsideMounts       = "outside_sandbox_mounts"
	DenialPathNotFound        = "path_not_found"
	DenialGuardianTimeout     = "guardian_timeout"
	DenialGuardianDenied      = "guardian_denied"
	DenialGuardianUnavailable = "guardian_unavailable"
	DenialQuotaExceeded       = "quota_exceeded"
	DenialTimeout             = "sandbox_timeout"
	// DenialShellPolicy is the shell's own base-policy refusal (byte limits,
	// symlink denial) as reported by the structural trace channel.
	DenialShellPolicy = "shell_policy_denied"
	// DenialBuiltinNotInView is a shell builtin outside the sandbox's closed
	// builtin set (source/eval/exec/mapfile and the dispatch escapes).
	DenialBuiltinNotInView = "builtin_not_in_view"
	// DenialCommandRule is an explicit command rule refusal (a deny rule, or a
	// guardian rule that did not allow the request).
	DenialCommandRule = "command_rule_denied"
)

// Error is the typed failure. Denials carries the per-request facts of a run
// that executed but was (partly) refused.
type Error struct {
	Code    Code
	Message string
	Denials []Denial
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.Err.Error()
	}
	return string(e.Code) + ": " + e.Message
}

// Unwrap exposes the cause.
func (e *Error) Unwrap() error { return e.Err }

// errorf builds a typed error.
func errorf(code Code, format string, args ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf reports the typed code of err ("" for an untyped error).
func CodeOf(err error) Code {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	return ""
}

// Denial is one refused request inside a run.
type Denial struct {
	Code    string `json:"code"`
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Action  string `json:"action,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
