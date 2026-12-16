package sandbox

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// GuardianRequest is one intercepted file/command request. The owning (parent)
// Bot decides it through a durable decision opened on that Bot's session; the
// request is the audit identity of the question (who asked, for which sandbox,
// under which rule, on which resolved subject).
type GuardianRequest struct {
	ID          string    `json:"id"`
	TenantID    uuid.UUID `json:"tenantId"`
	SandboxID   uuid.UUID `json:"sandboxId"`
	SandboxName string    `json:"sandbox"`
	// Owner is the sandbox owner at request time. It is the authority a decision
	// answer is checked against; it is never derived from model input. For an
	// INHERITED protection (a deny/guardian rule declared by a sibling over the
	// same host root) Owner is the declaring definition's owner, not the running
	// definition's: the declaration is what withholds the reach.
	Owner Owner `json:"owner"`
	// SourceSandboxID and SourceSandboxName identify the declaring definition
	// when the request comes from an inherited protection. They are empty when
	// the running definition declared the rule itself.
	SourceSandboxID   uuid.UUID `json:"sourceSandboxId,omitempty"`
	SourceSandboxName string    `json:"sourceSandboxName,omitempty"`
	// Kind is "command", "builtin" or "file".
	Kind string `json:"kind"`
	// Subject is what the run attempted: the command name (an alias stays the
	// alias) or the sandbox path.
	Subject string `json:"subject"`
	// Resolved is the identity the rule language actually matched: the alias
	// target command or the source path an alias exposes. It is never empty in
	// production; it is the "resolved command/path" of the audit.
	Resolved string `json:"resolved,omitempty"`
	// Rule is the guardian rule that intercepted the request (a command name or
	// a sandbox path prefix).
	Rule string `json:"rule,omitempty"`
	// Action is the file action (read, stat, write, ...), empty for commands.
	Action        string    `json:"action,omitempty"`
	CallerBot     string    `json:"callerBot,omitempty"`
	CallerAccount uuid.UUID `json:"callerAccount,omitempty"`
	// CallerSessionID is the session the run runs in. The transport resolves the
	// owning parent session from it; the answer is bound to the resolved
	// session, so neither a sibling nor a child session can approve.
	CallerSessionID uuid.UUID `json:"callerSessionId,omitempty"`
	Deadline        time.Time `json:"deadline"`
}

// GuardianDecision is the owning Bot's answer.
type GuardianDecision struct {
	Allowed   bool   `json:"allowed"`
	DecidedBy string `json:"decidedBy,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Guardian transport failures. The runner maps them onto the stable denial
// vocabulary; a transport that cannot decide is never an allow.
var (
	// ErrGuardianTimeout reports that the request reached its deadline without
	// an answer. A late answer is stale and must not resurrect it.
	ErrGuardianTimeout = errors.New("sandbox: guardian decision timed out")
	// ErrGuardianUnavailable reports that no decision transport (or no owning
	// parent session) can carry the request in this deployment.
	ErrGuardianUnavailable = errors.New("sandbox: guardian decision transport is unavailable")
)

// Approver verifies the operator/guardian consent handle for a loosening
// update. It is a separate seam from Guardian because the approval may come
// from a human operator surface rather than the owning Bot; nil means the
// deployment has no approval channel and every loosening is refused.
type Approver interface {
	// ApproveLoosening returns nil only when token is a valid consent handle for
	// this exact loosening. Implementations MUST bind the token to the caller,
	// the sandbox and the change, and MUST refuse a token they did not issue.
	ApproveLoosening(ctx context.Context, caller Caller, current, candidate Definition, token string) error
}

// Guardian is the decision transport seam. A nil Guardian denies every
// guardian request (guardian_unavailable). The production transport opens a
// real pending decision on the owning (parent) Bot's session and waits for it;
// a missing answer, a timeout, a transport error or an unauthorized decider is
// a denial, never an allow.
type Guardian interface {
	// Decide answers one request. Returning an error or not answering before
	// ctx's deadline is a denial; the caller never proceeds on uncertainty.
	// ErrGuardianTimeout and ErrGuardianUnavailable carry the stable reason.
	Decide(ctx context.Context, request GuardianRequest) (GuardianDecision, error)
}

// GuardianAnswerAuthorizer is an optional extension of Guardian. The HTTP
// decision route asks it before recording an answer, because that route is
// gated by session.write, not by the sandbox owner rule the tool path applies.
// A Guardian that does not implement it cannot have its decisions answered over
// HTTP (fail closed); the tool's `sandbox decide` action is unaffected.
type GuardianAnswerAuthorizer interface {
	// AuthorizeGuardianAnswer returns the strict caller deadline and nil only
	// when caller is the sandbox owner and sessionID is the exact session the
	// decision was opened on. The deadline is passed to the broker's answer
	// path, which enforces it under the decision's keyed lock; an answer and the
	// caller's timeout settle therefore cannot both win.
	AuthorizeGuardianAnswer(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, caller Caller) (time.Time, error)
}

// GuardianFunc adapts a function into a Guardian.
type GuardianFunc func(ctx context.Context, request GuardianRequest) (GuardianDecision, error)

// Decide implements Guardian.
func (f GuardianFunc) Decide(ctx context.Context, request GuardianRequest) (GuardianDecision, error) {
	return f(ctx, request)
}
