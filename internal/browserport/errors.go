package browserport

// Command is one operation in the closed browser command set. The values are
// the contract: an adapter MUST NOT expose vendor command names, and a request
// outside this set fails with unsupported without touching a browser.
type Command string

// The closed command set. Keep this list and CommandNames in lockstep; the
// conformance suite pins both.
const (
	CommandOpen       Command = "open"
	CommandRead       Command = "read"
	CommandSnapshot   Command = "snapshot"
	CommandClick      Command = "click"
	CommandFill       Command = "fill"
	CommandPress      Command = "press"
	CommandScroll     Command = "scroll"
	CommandWaitFor    Command = "waitFor"
	CommandUpload     Command = "upload"
	CommandDownload   Command = "download"
	CommandScreenshot Command = "screenshot"
	CommandGetState   Command = "getState"

	// Control operations. They are part of the contract but are not page
	// commands; resume re-observes a human challenge, release/close drop the
	// lease.
	CommandResume  Command = "resume"
	CommandRelease Command = "release"
	CommandClose   Command = "close"
)

// commandSet is the closed lookup table.
var commandSet = map[Command]bool{
	CommandOpen: true, CommandRead: true, CommandSnapshot: true,
	CommandClick: true, CommandFill: true, CommandPress: true,
	CommandScroll: true, CommandWaitFor: true, CommandUpload: true,
	CommandDownload: true, CommandScreenshot: true, CommandGetState: true,
	CommandResume: true, CommandRelease: true, CommandClose: true,
}

// CommandNames returns the closed command set in contract order. The slice is
// a copy; callers cannot mutate the registry.
func CommandNames() []Command {
	return []Command{
		CommandOpen, CommandRead, CommandSnapshot, CommandClick, CommandFill,
		CommandPress, CommandScroll, CommandWaitFor, CommandUpload,
		CommandDownload, CommandScreenshot, CommandGetState, CommandResume,
		CommandRelease, CommandClose,
	}
}

// Valid reports whether c is in the closed command set.
func (c Command) Valid() bool { return commandSet[c] }

// IsPageCommand reports whether c acts on a page (everything except the
// control operations).
func (c Command) IsPageCommand() bool {
	return c.Valid() && c != CommandResume && c != CommandRelease && c != CommandClose
}

// IsReadOnly reports whether c has no side effect and may be retried within
// the deadline. A retry policy is a host decision; this predicate is the
// contract input to it.
func (c Command) IsReadOnly() bool {
	switch c {
	case CommandRead, CommandSnapshot, CommandGetState, CommandScreenshot:
		return true
	default:
		return false
	}
}

// Outcome is the typed result class. A command result always carries exactly
// one of these.
type Outcome string

// The typed outcomes. `failed` is an ordinary typed failure; timeout,
// cancelled and unknown_outcome are distinct because their retry semantics
// differ.
const (
	OutcomeOK             Outcome = "ok"
	OutcomeNeedsHuman     Outcome = "needs_human"
	OutcomeTimeout        Outcome = "timeout"
	OutcomeCancelled      Outcome = "cancelled"
	OutcomeUnknownOutcome Outcome = "unknown_outcome"
	OutcomeFailed         Outcome = "failed"
)

// outcomeSet is the closed lookup table.
var outcomeSet = map[Outcome]bool{
	OutcomeOK: true, OutcomeNeedsHuman: true, OutcomeTimeout: true,
	OutcomeCancelled: true, OutcomeUnknownOutcome: true, OutcomeFailed: true,
}

// OutcomeNames returns the closed outcome set in contract order.
func OutcomeNames() []Outcome {
	return []Outcome{
		OutcomeOK, OutcomeNeedsHuman, OutcomeTimeout, OutcomeCancelled,
		OutcomeUnknownOutcome, OutcomeFailed,
	}
}

// Valid reports whether o is in the closed outcome set.
func (o Outcome) Valid() bool { return outcomeSet[o] }

// ErrorCode is the closed typed reason a browser operation failed. It is what
// audit rows and callers key on; messages are for humans and never carry page
// content or credentials.
type ErrorCode string

// The closed error-code vocabulary (design section 5).
const (
	CodeInvalidRequest     ErrorCode = "invalid_request"
	CodeNotFound           ErrorCode = "not_found"
	CodeProfileBusy        ErrorCode = "profile_busy"
	CodeLeaseLost          ErrorCode = "lease_lost"
	CodeNeedsHuman         ErrorCode = "needs_human"
	CodeTimeout            ErrorCode = "timeout"
	CodeCancelled          ErrorCode = "cancelled"
	CodeUnknownOutcome     ErrorCode = "unknown_outcome"
	CodeUnsupported        ErrorCode = "unsupported"
	CodeAdapterUnavailable ErrorCode = "adapter_unavailable"
	CodePolicyDenied       ErrorCode = "policy_denied"
)

// codeSet is the closed lookup table.
var codeSet = map[ErrorCode]bool{
	CodeInvalidRequest: true, CodeNotFound: true, CodeProfileBusy: true,
	CodeLeaseLost: true, CodeNeedsHuman: true, CodeTimeout: true,
	CodeCancelled: true, CodeUnknownOutcome: true, CodeUnsupported: true,
	CodeAdapterUnavailable: true, CodePolicyDenied: true,
}

// ErrorCodeNames returns the closed error-code vocabulary in contract order.
func ErrorCodeNames() []ErrorCode {
	return []ErrorCode{
		CodeInvalidRequest, CodeNotFound, CodeProfileBusy, CodeLeaseLost,
		CodeNeedsHuman, CodeTimeout, CodeCancelled, CodeUnknownOutcome,
		CodeUnsupported, CodeAdapterUnavailable, CodePolicyDenied,
	}
}

// Valid reports whether c is in the closed error-code vocabulary.
func (c ErrorCode) Valid() bool { return codeSet[c] }

// HumanReason is the closed reason a browser action needs a human.
type HumanReason string

// The closed human-in-the-loop reasons (design section 4). CAPTCHA solving is a
// human action, never an adapter feature; CA certificates and USB keys are
// out of scope and report unsupported.
const (
	HumanLogin   HumanReason = "login"
	Human2FA     HumanReason = "2fa"
	HumanCaptcha HumanReason = "captcha"
	HumanConsent HumanReason = "consent"
	HumanOther   HumanReason = "other"
)

// humanReasonSet is the closed lookup table.
var humanReasonSet = map[HumanReason]bool{
	HumanLogin: true, Human2FA: true, HumanCaptcha: true,
	HumanConsent: true, HumanOther: true,
}

// HumanReasonNames returns the closed human reasons in contract order.
func HumanReasonNames() []HumanReason {
	return []HumanReason{HumanLogin, Human2FA, HumanCaptcha, HumanConsent, HumanOther}
}

// Valid reports whether r is in the closed human-reason set.
func (r HumanReason) Valid() bool { return humanReasonSet[r] }

// Error is the typed failure of a browser operation. It never carries page
// content, form values, cookies or credentials.
type Error struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message,omitempty"`
	// Retryable is the contract's retry guidance. A side-effecting timeout or
	// an unknown_outcome is never retryable automatically.
	Retryable bool `json:"retryable"`
	// RetryAfterMs is the bounded hint a profile_busy refusal carries.
	RetryAfterMs int64 `json:"retryAfterMs,omitempty"`
}

// Error implements the error interface so callers can log it with %v.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Message
}
