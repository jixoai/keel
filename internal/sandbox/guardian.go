package sandbox

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// GuardianRequest is one intercepted file/command request. The owning Bot
// decides it through the sandbox decision primitive (slice 2); until then the
// service treats a missing decision transport as a denial.
type GuardianRequest struct {
	ID          string    `json:"id"`
	TenantID    uuid.UUID `json:"tenantId"`
	SandboxID   uuid.UUID `json:"sandboxId"`
	SandboxName string    `json:"sandbox"`
	Kind        string    `json:"kind"`    // "command" | "file"
	Subject     string    `json:"subject"` // command name or sandbox path
	Action      string    `json:"action,omitempty"`
	CallerBot   string    `json:"callerBot,omitempty"`
	Deadline    time.Time `json:"deadline"`
}

// GuardianDecision is the owning Bot's answer.
type GuardianDecision struct {
	Allowed   bool   `json:"allowed"`
	DecidedBy string `json:"decidedBy,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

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

// Guardian is the decision transport seam. Slice 1 ships no transport: a nil
// Guardian denies every guardian request (guardian_unavailable). Tests inject a
// blocking or deciding implementation. The notify + `sandbox decide` loop is
// slice 2 and must satisfy the same interface.
type Guardian interface {
	// Decide answers one request. Returning an error or not answering before
	// ctx's deadline is a denial; the caller never proceeds on uncertainty.
	Decide(ctx context.Context, request GuardianRequest) (GuardianDecision, error)
}

// GuardianFunc adapts a function into a Guardian.
type GuardianFunc func(ctx context.Context, request GuardianRequest) (GuardianDecision, error)

// Decide implements Guardian.
func (f GuardianFunc) Decide(ctx context.Context, request GuardianRequest) (GuardianDecision, error) {
	return f(ctx, request)
}
