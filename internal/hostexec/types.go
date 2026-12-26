// Package hostexec wires the session bash host-execution contract (change
// keel-bash-host-exec, #621; Slice S2): the per-session command view (virtual
// registry + injected commands + permitted host executables), the policy hook
// that enforces the effective `shell.host_exec` policy at every command start,
// the assembly-layer host command wrappers (from internal/hostcmd), the
// guardian interception and the tenant-safe audit events.
//
// Dependency direction: this package imports internal/bashbridge,
// internal/hostcmd, internal/access and internal/execpolicy. internal/bashbridge
// never imports this package or internal/hostcmd (architecture guard), and
// internal/hostcmd never imports bashbridge: the wrapper passes the opaque
// invocation filesystem here as a structural interface.
package hostexec

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
)

// Audit event names (structured logs, sandbox plane convention:
// internal/sandbox/service.go's "sandbox audit" log records). Tenant-facing
// fields never carry an absolute host path or an ENV value (design §6.7).
const (
	EventHostCommand    = "session.host_command"
	EventHostExecDenied = "session.host_exec_denied"
	EventGuardian       = "bash.host_exec.guardian"
)

// Stable denial reasons (typed vocabulary, never prose parsed from stderr).
const (
	ReasonPolicyDenied        = "policy_denied"
	ReasonDefaultDeny         = "default_deny"
	ReasonCommandNotInView    = "command_not_in_view"
	ReasonGuardianDenied      = "guardian_denied"
	ReasonGuardianTimeout     = "guardian_timeout"
	ReasonGuardianUnavailable = "guardian_unavailable"
	ReasonPolicyUnavailable   = "policy_unavailable"
)

// DenialMarker prefixes hook refusal errors. The bridge wraps the hook's error
// text into gbash's structural policy.denied trace event; the trace observer
// uses the marker to tell hook refusals (already audited synchronously) from a
// view refusal (audited by the trace observer) and from base-policy refusals.
const DenialMarker = "host_exec_denied: "

// Event is one tenant-safe structured audit event. All identifiers are
// tenant-safe: no path, no ENV value, no secret (design §6.7).
type Event struct {
	Event     string
	TenantID  string
	SessionID string
	JobID     string
	CallID    string

	// Command attribution.
	Subject  string // the command/builtin basename the session typed
	Resolved string // the alias target identity
	Kind     string // "command" or "builtin"

	// Policy attribution.
	ScopeKind string // tenant|account|bot|session|deployment
	ScopeID   string
	Rule      string
	Mode      string // allow|deny|guardian
	Reason    string

	// Execution result (session.host_command).
	ExitCode  int
	Duration  time.Duration
	Canceled  bool
	TimedOut  bool
	Truncated bool
	Error     string

	// Guardian decision (bash.host_exec.guardian).
	RequestID string
	Decision  string // allow|deny|timeout|unavailable|canceled
	DecidedBy string
	Deadline  string
	Detail    string
}

// GuardianRequest is one intercepted host-exec guardian question. The declaring
// policy subject (Scope) is the authority a decision answer is checked against
// (design §4.5): bot-scope -> that bot's principal in the highest parent-chain
// session owned by it; account-scope -> that account's principal; session-scope
// -> that session's principal in the exact bound session.
type GuardianRequest struct {
	ID              string
	TenantID        uuid.UUID
	CallerSessionID uuid.UUID
	Command         string
	Resolved        string
	Rule            string
	Scope           access.PolicySubject
	Deadline        time.Time
	// CallerBot/CallerAccount are the requester's attribution (audit only, never
	// authority).
	CallerBot     string
	CallerAccount uuid.UUID
}

// GuardianDecision is the declaring authority's answer to a GuardianRequest.
type GuardianDecision struct {
	Allowed   bool
	DecidedBy string
	Reason    string
	RequestID string
}

// Guardian transport errors. They are the stable denial vocabulary; a transport
// that cannot decide is never an allow (fail closed).
var (
	// ErrGuardianTimeout reports that the request reached its deadline without an
	// answer.
	ErrGuardianTimeout = errors.New("hostexec: guardian decision timed out")
	// ErrGuardianUnavailable reports that no decision transport or no declaring
	// authority session can carry the request.
	ErrGuardianUnavailable = errors.New("hostexec: guardian decision transport is unavailable")
	// ErrGuardianDenied reports a negative answer from the declaring authority.
	ErrGuardianDenied = errors.New("hostexec: guardian denied the request")
)

// Guardian is the decision transport seam. A nil Guardian denies every
// guardian request (guardian_unavailable).
type Guardian interface {
	Decide(ctx context.Context, request GuardianRequest) (GuardianDecision, error)
}

// Guardian answer vocabulary. A caller outside the declaring authority, in a
// different session, or a late answer is refused with a stable code; the tool
// surface and the HTTP route map these to their own typed errors.
var (
	// ErrGuardianNotBound reports that the decision broker is not wired yet.
	ErrGuardianNotBound = errors.New("hostexec: the decision broker is not wired")
	// ErrGuardianRequestNotFound reports an unknown request id (also the answer
	// for a foreign tenant, so one tenant cannot probe another's requests).
	ErrGuardianRequestNotFound = errors.New("hostexec: guardian request not found")
	// ErrGuardianNotAuthorized reports a caller that is not the declaring
	// authority of the pending guardian rule.
	ErrGuardianNotAuthorized = errors.New("hostexec: only the declaring authority may decide")
	// ErrGuardianNotParent reports a caller whose session is not the exact bound
	// parent session the decision was opened on.
	ErrGuardianNotParent = errors.New("hostexec: only the owning parent session may decide")
	// ErrGuardianStale reports a request that already reached a terminal state.
	ErrGuardianStale = errors.New("hostexec: guardian request is already settled")
	// ErrGuardianInvalidDecision reports an answer outside allow/deny.
	ErrGuardianInvalidDecision = errors.New("hostexec: decision must be allow or deny")
)

// AllowOption and DenyOption are the only options a host-exec guardian decision
// carries; anything else is a denial.
const (
	AllowOption = "allow"
	DenyOption  = "deny"
)

// GuardianKind is the dedicated approval decision kind for session host-exec
// guardian questions (approval.KindHostExecGuardian).
const GuardianKind = "bash.host_exec.guardian"

// Caller is the identity an answer/decision is checked against: the tenant, the
// Bot handle (for a bot principal) and the account, running in a session.
type Caller struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	BotID     string
	SessionID uuid.UUID
}
