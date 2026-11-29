package plugincontext

import (
	"errors"
	"fmt"
)

// ErrorCode is the stable, typed reason a trusted-context operation failed. It
// is what audit rows and sidecar-visible refusals carry; it never contains an
// envelope field or signature.
type ErrorCode string

const (
	// CodeMalformed means the envelope (or its token) is not a valid v1
	// envelope: missing fields, a bad base64/JSON shape, or an impossible
	// window.
	CodeMalformed ErrorCode = "malformed"
	// CodeSignatureMismatch means the HMAC did not verify.
	CodeSignatureMismatch ErrorCode = "signature_mismatch"
	// CodeExpired means now is past exp.
	CodeExpired ErrorCode = "expired"
	// CodeNotYetValid means issuedAt is in the future beyond the skew budget.
	CodeNotYetValid ErrorCode = "not_yet_valid"
	// CodeTTLExceeded means the envelope window is longer than the verifier's
	// maximum, so a leaked token would live too long.
	CodeTTLExceeded ErrorCode = "ttl_exceeded"
	// CodeReplay means the nonce is unknown or already consumed.
	CodeReplay ErrorCode = "replayed"
	// CodeReplayCapacity means the bounded nonce registry is full of live
	// entries; signing fails closed instead of growing without bound.
	CodeReplayCapacity ErrorCode = "replay_registry_full"
	// CodeAudienceMismatch means the envelope was signed for another plugin,
	// tool or tool call.
	CodeAudienceMismatch ErrorCode = "audience_mismatch"
	// CodeUnknownPermission means a permission key is outside the closed host
	// registry.
	CodeUnknownPermission ErrorCode = "unknown_permission"
	// CodeWeakSecret means the deployment secret cannot key HMAC-SHA256.
	CodeWeakSecret ErrorCode = "weak_secret"
	// CodeModelMeta means the model tried to supply protocol metadata (`_meta`
	// or a `keel.invocation` object) through tool arguments.
	CodeModelMeta ErrorCode = "model_supplied_meta"
	// CodeUnauthorized means a callback request did not present the service
	// secret.
	CodeUnauthorized ErrorCode = "unauthorized"
	// CodeNotLoopback means a callback request arrived from outside the
	// loopback interface while the service is loopback-only.
	CodeNotLoopback ErrorCode = "not_loopback"
	// CodeNoPrincipal means a trusted tool was called without a resolvable
	// session principal (no tenant/session scope, an unowned or disabled
	// account, an archived Bot). The call is refused; there is no args-only
	// fallback.
	CodeNoPrincipal ErrorCode = "no_principal"
	// CodeUnavailable means the trusted-context seam is not armed (no signer or
	// resolver) or the sidecar lost the capability.
	CodeUnavailable ErrorCode = "unavailable"
)

// Sentinel errors for errors.Is. Each typed *Error unwraps to one of them.
var (
	ErrMalformed         = errors.New("plugincontext: malformed invocation envelope")
	ErrSignature         = errors.New("plugincontext: invocation signature mismatch")
	ErrExpired           = errors.New("plugincontext: invocation envelope expired")
	ErrNotYetValid       = errors.New("plugincontext: invocation envelope not yet valid")
	ErrTTLExceeded       = errors.New("plugincontext: invocation TTL exceeds the maximum")
	ErrReplay            = errors.New("plugincontext: invocation nonce replayed")
	ErrReplayCapacity    = errors.New("plugincontext: replay registry is full")
	ErrAudience          = errors.New("plugincontext: invocation audience mismatch")
	ErrUnknownPermission = errors.New("plugincontext: permission key is outside the closed registry")
	ErrWeakSecret        = errors.New("plugincontext: deployment secret is too weak")
	ErrModelMeta         = errors.New("plugincontext: model-supplied protocol metadata")
	ErrUnauthorized      = errors.New("plugincontext: verification callback not authorized")
	ErrNotLoopback       = errors.New("plugincontext: verification callback is loopback-only")
	ErrNoPrincipal       = errors.New("plugincontext: no trusted session principal")
	ErrUnavailable       = errors.New("plugincontext: trusted context is not available")
)

// Error is the typed failure of an envelope operation.
type Error struct {
	Code   ErrorCode
	Detail string
	err    error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Detail == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Detail
}

// Unwrap exposes the sentinel for errors.Is.
func (e *Error) Unwrap() error { return e.err }

// CodeOf returns the typed code of err (empty for an untyped error).
func CodeOf(err error) ErrorCode {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	return ""
}

func fail(code ErrorCode, sentinel error, format string, args ...any) *Error {
	detail := ""
	if format != "" {
		detail = fmt.Sprintf(format, args...)
	}
	return &Error{Code: code, Detail: detail, err: sentinel}
}

// Errorf builds a typed error for callers outside this package (the harness
// seam maps its own refusals into the same vocabulary). The sentinel may be nil
// when the caller only needs the typed code.
func Errorf(code ErrorCode, sentinel error, format string, args ...any) *Error {
	return fail(code, sentinel, format, args...)
}
