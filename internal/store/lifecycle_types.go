package store

// Durable run-lifecycle primitives (change: keel-durable-run-lifecycle).
//
// A Run is one accepted logical execution bound at creation to tenant, session,
// task, kind, lineage and created_epoch; its identity fields are immutable and
// status is a mutable lifecycle field. A RunAttempt is one worker execution of
// that Run, fenced by a per-Run monotonic lease_epoch. Session ordering is one
// head_run_id plus a durable FIFO queue. Stop is a per-tenant epoch + batch
// whose target set is locked and mutated in one transaction.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Run kind vocabulary.
const (
	RunKindUserTurn   = "user_turn"
	RunKindTrigger    = "trigger"
	RunKindSubagent   = "subagent"
	RunKindTeam       = "team"
	RunKindCompaction = "compaction"
	RunKindMigration  = "migration"
)

// Run status vocabulary. RunQueued/RunPending/RunRunning/RunDone/RunFailed are
// shared with the legacy store.Run projection; cancellations use the American
// spelling everywhere on write (historical "cancelled" is a read-side alias).
const (
	RunStatusQueued    = "queued"
	RunStatusPending   = "pending"
	RunStatusRunning   = "running"
	RunStatusCanceling = "canceling"
	RunStatusCanceled  = "canceled"
	RunStatusDone      = "done"
	RunStatusFailed    = "failed"
)

// Attempt status vocabulary.
const (
	AttemptStatusRunning   = "running"
	AttemptStatusCanceling = "canceling"
	AttemptStatusSettled   = "settled"
	AttemptStatusCanceled  = "canceled"
	AttemptStatusAbandoned = "abandoned"
	AttemptStatusFailed    = "failed"
)

// Queue reason vocabulary for status='queued'.
const (
	QueueReasonSession   = "session"
	QueueReasonPlacement = "placement"
	QueueReasonSpawn     = "spawn"
)

// Queue block reasons. A block reason is legal only on a placement-queued Run.
const (
	QueueBlockTenantQuota            = "tenant_quota"
	QueueBlockGroupConcurrency       = "group_concurrency"
	QueueBlockGroupMemory            = "group_memory"
	QueueBlockGroupStatus            = "group_status"
	QueueBlockPlacementUnavailable   = "placement_unavailable"
	QueueBlockPlacementLeaseExpired  = "placement_lease_expired"
	QueueBlockPlacementLeaseHeld     = "placement_lease_held"
	QueueBlockPlacementEpochMismatch = "placement_epoch_mismatch"
)

// Session spawn state vocabulary.
const (
	SpawnStateNone     = "none"
	SpawnStatePending  = "pending"
	SpawnStateConsumed = "consumed"
	SpawnStateCanceled = "canceled"
)

// Stop scope vocabulary.
const (
	StopScopeRun            = "run"
	StopScopeRootRun        = "root_run"
	StopScopeSession        = "session"
	StopScopeSessionSubtree = "session_subtree"
	StopScopeTenant         = "tenant"
)

// Stop cancel outcomes (run.canceled payload and decision table).
const (
	CancelOutcomeQueuedCanceled   = "queued_canceled"
	CancelOutcomeAttemptCanceled  = "attempt_canceled"
	CancelOutcomeAttemptExpired   = "attempt_expired"
	CancelOutcomeAttemptAbandoned = "attempt_abandoned"
	CancelOutcomeAttemptTerminal  = "attempt_terminal"
	CancelOutcomeAttemptMissing   = "attempt_missing"
	CancelOutcomeRecovered        = "recovered"
	CancelOutcomeMigration        = "migration"
	CancelOutcomeSpawnAttachFail  = "spawn_attach_failed"
	CancelOutcomeSpawnTimeout     = "spawn_timeout"
)

// Typed lifecycle errors. Callers branch with errors.Is.
var (
	// ErrTaskCardMissing: a Run creation named no card in the session.
	ErrTaskCardMissing = errors.New("store: run task card does not exist in session")
	// ErrTaskCardClosed: a Run creation targeted a closed task card.
	ErrTaskCardClosed = errors.New("store: run task card is closed")
	// ErrRunNotFound: no Run row with that id in the tenant.
	ErrRunNotFound = errors.New("store: run not found")
	// ErrStopScopeNotFound: the scope's run/session does not exist.
	ErrStopScopeNotFound = errors.New("store: stop scope not found")
	// ErrStopRequestIDRequired: BeginStop requires a durable request id.
	ErrStopRequestIDRequired = errors.New("store: stop request id is required")
	// ErrStopRequestConflict: a request id was reused with a different scope.
	ErrStopRequestConflict = errors.New("store: stop request id already names a different scope")
	// ErrStopRouteMismatch: root_run scope named a Run that is not its own root.
	ErrStopRouteMismatch = errors.New("store: stop scope does not match the resource route")
	// ErrInvalidStopScope: malformed stop scope.
	ErrInvalidStopScope = errors.New("store: invalid stop scope")
	// ErrLineageTooDeep: session_subtree expansion exceeded the 64-session bound.
	ErrLineageTooDeep = errors.New("store: session subtree lineage exceeds 64 sessions")
	// ErrRunCanceled: a stop tombstone/canceled state refuses the operation.
	ErrRunCanceled = errors.New("store: run is canceled")
	// ErrSpawnAttachFailed: deterministic spawn attach failure.
	ErrSpawnAttachFailed = errors.New("store: spawn placeholder attach failed")
	// ErrNoSpawnPlaceholder: the session has no pending spawn placeholder.
	ErrNoSpawnPlaceholder = errors.New("store: session has no pending spawn placeholder")
	// ErrTaskIdempotencyKeyInvalid: a supplied task idempotency key is empty,
	// whitespace-only, or longer than 200 characters.
	ErrTaskIdempotencyKeyInvalid = errors.New("store: task idempotency key is invalid")
	// ErrTaskIdempotencyConflict: a supplied key/fingerprint conflicts with an
	// existing logical action row.
	ErrTaskIdempotencyConflict = errors.New("store: task idempotency key conflicts with existing action")
)

// RunRecord is one immutable-identity Run row with its mutable lifecycle state.
type RunRecord struct {
	TenantID         uuid.UUID
	RunID            uuid.UUID
	SessionID        uuid.UUID
	TaskID           uuid.UUID
	Kind             string
	Status           string
	QueueReason      string
	QueueBlockReason string
	ParentRunID      *uuid.UUID
	RootRunID        uuid.UUID
	CreatedEpoch     int64
	StartSeq         int64
	CursorSeq        int64
	ReadWatermark    int64
	PendingInput     bool
	AttemptCount     int
	GroupID          *uuid.UUID
	QueueSeq         *int64
	MemoryBytes      int64
	LastError        string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// RunAttemptRecord is one immutable-identity attempt of a Run.
type RunAttemptRecord struct {
	TenantID          uuid.UUID
	AttemptID         uuid.UUID
	RunID             uuid.UUID
	Owner             string
	LeaseEpoch        int64
	Status            string
	LeaseUntil        *time.Time
	LoadoutID         string
	LoadoutRevision   int64
	LoadoutGeneration int64
	Outcome           string
	StartedAt         time.Time
	EndedAt           *time.Time
}

// SessionRunState is the session's durable run/task/lineage pointers as read
// under the session row lock.
type SessionRunState struct {
	TenantID             uuid.UUID
	SessionID            uuid.UUID
	StateOwner           string
	HeadRunID            *uuid.UUID
	LastRunID            *uuid.UUID
	ActiveTaskID         *uuid.UUID
	NextRunQueueSeq      int64
	LineageRootRunID     *uuid.UUID
	SpawnParentSessionID *uuid.UUID
	SpawnParentRunID     *uuid.UUID
	SpawnRootRunID       *uuid.UUID
	SpawnState           string
}

// CreateRunRequest creates one Run in the same transaction as its triggering
// fact (or via Store.CreateRun for a standalone test/primitive call).
type CreateRunRequest struct {
	TenantID     uuid.UUID
	SessionID    uuid.UUID
	TaskID       uuid.UUID // zero resolves the session's active/initial card
	RunID        uuid.UUID // zero mints a fresh UUID
	Kind         string    // empty defaults to user_turn
	StartSeq     int64
	PendingInput bool
	GroupID      *uuid.UUID
	MemoryBytes  int64
	// ParentRunID/RootRunID optionally override lineage for tests/callers that
	// have an explicit creator; zero keeps the session-lineage rules.
	ParentRunID *uuid.UUID
	RootRunID   *uuid.UUID
}

// CreatedRun is the outcome of one Run creation (queued=false for a pending
// head).
type CreatedRun struct {
	Run      RunRecord
	Queued   bool
	QueueSeq *int64
}

// SpawnPlaceholderRequest creates the queued spawn placeholder Run and writes
// the child session's four lineage columns + active task pointer atomically.
type SpawnPlaceholderRequest struct {
	TenantID             uuid.UUID
	SessionID            uuid.UUID // child session
	TaskID               uuid.UUID // child task card (must exist and be open)
	RunID                uuid.UUID // optional
	Kind                 string    // subagent|team
	SpawnParentSessionID uuid.UUID
	SpawnParentRunID     uuid.UUID
	SpawnRootRunID       uuid.UUID
}

// SpawnAttachRequest attaches the child's first input to its pending spawn
// placeholder Run, promoting it to pending and consuming spawn_state.
type SpawnAttachRequest struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	InputSeq  int64
}

// StopScope names the target set of one stop request. ResourceID is the route
// resource id included in the canonical scope_hash.
type StopScope struct {
	Kind string
	// Route names the HTTP/external route that produced the scope. It is part
	// of scope_hash so the subagent route and an explicit session_subtree stop
	// on the same child cannot replay each other's request id. Empty derives
	// the route from Kind for store-level callers.
	Route      string
	ResourceID uuid.UUID
	RunID      *uuid.UUID
	SessionID  *uuid.UUID
}

// BeginStopRequest is one idempotent stop request.
type BeginStopRequest struct {
	TenantID  uuid.UUID
	RequestID string
	Scope     StopScope
	Reason    string
}

// StopTarget is one target's historical stop facts (statusBefore/statusAfter
// from run_cancels) plus its current Run status read in the same transaction.
type StopTarget struct {
	RunID        uuid.UUID
	SessionID    uuid.UUID
	AttemptID    *uuid.UUID
	TaskID       uuid.UUID
	StatusBefore string
	StatusAfter  string
	Status       string
	Terminal     bool
}

// StopResult is the durable answer of BeginStop. Replayed is true when an
// existing batch was returned instead of creating a new epoch/targets.
type StopResult struct {
	StopID  uuid.UUID
	Epoch   int64
	Targets []StopTarget
	// ScopeSessions lists the sessions in the stop scope that have at least one
	// Run created before the stop epoch (terminal Runs included). Targets
	// excludes terminal Runs, so a zero-target stop still names these sessions:
	// the hosting process stops their transient resources (for example a
	// pending BrowserPort needs_human lease renewal). A session with no Run in
	// scope is omitted.
	ScopeSessions []uuid.UUID
	Replayed      bool
}

// StopBatchRecord is one durable stop_batches row.
type StopBatchRecord struct {
	TenantID       uuid.UUID
	StopID         uuid.UUID
	RequestID      string
	ScopeHash      string
	ScopeKind      string
	ScopeRunID     *uuid.UUID
	ScopeSessionID *uuid.UUID
	Epoch          *int64
	Reason         string
	CreatedAt      time.Time
}

// RunCancelRecord is one run_cancels target row.
type RunCancelRecord struct {
	TenantID     uuid.UUID
	StopID       uuid.UUID
	RunID        uuid.UUID
	AttemptID    *uuid.UUID
	Epoch        int64
	StatusBefore string
	StatusAfter  string
	Reason       string
	RequestedAt  time.Time
}

// CUActionLedgerRecord is one logical-action idempotency row.
type CUActionLedgerRecord struct {
	TenantID           uuid.UUID
	TaskID             uuid.UUID
	LogicalActionID    string
	IdempotencyKey     string
	RunID              *uuid.UUID
	AttemptID          *uuid.UUID
	Owner              string
	OwnerEpoch         int64
	OwnerLeaseUntil    *time.Time
	State              string
	CommandFingerprint string
	ResultPayload      string
	FailurePayload     string
	ResendCount        int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ValidRunKind reports whether kind belongs to the closed Run kind vocabulary.
func ValidRunKind(kind string) bool {
	switch kind {
	case RunKindUserTurn, RunKindTrigger, RunKindSubagent, RunKindTeam,
		RunKindCompaction, RunKindMigration:
		return true
	}
	return false
}

// ValidRunStatus reports whether status belongs to the closed Run vocabulary.
func ValidRunStatus(status string) bool {
	switch status {
	case RunStatusQueued, RunStatusPending, RunStatusRunning, RunStatusCanceling,
		RunStatusCanceled, RunStatusDone, RunStatusFailed:
		return true
	}
	return false
}

// TerminalRunStatus reports whether status is a terminal Run state.
func TerminalRunStatus(status string) bool {
	return status == RunStatusCanceled || status == RunStatusDone || status == RunStatusFailed
}

// ValidAttemptStatus reports whether status belongs to the Attempt vocabulary.
func ValidAttemptStatus(status string) bool {
	switch status {
	case AttemptStatusRunning, AttemptStatusCanceling, AttemptStatusSettled,
		AttemptStatusCanceled, AttemptStatusAbandoned, AttemptStatusFailed:
		return true
	}
	return false
}

// ValidQueueReason reports whether reason belongs to the queue reason vocabulary.
func ValidQueueReason(reason string) bool {
	return reason == QueueReasonSession || reason == QueueReasonPlacement || reason == QueueReasonSpawn
}

// ValidQueueBlockReason reports whether reason belongs to the block vocabulary.
func ValidQueueBlockReason(reason string) bool {
	switch reason {
	case QueueBlockTenantQuota, QueueBlockGroupConcurrency, QueueBlockGroupMemory,
		QueueBlockGroupStatus, QueueBlockPlacementUnavailable,
		QueueBlockPlacementLeaseExpired, QueueBlockPlacementLeaseHeld,
		QueueBlockPlacementEpochMismatch:
		return true
	}
	return false
}

// stopScopeHash is SHA-256 over canonical JSON {route, scope_kind,
// resource_id, tenant_id}; the route kind and resource id make the same
// requestId on another route/scope conflict instead of replaying.
func stopScopeHash(tenantID uuid.UUID, scope StopScope) string {
	type scopeHashInput struct {
		Route      string `json:"route"`
		ScopeKind  string `json:"scope_kind"`
		ResourceID string `json:"resource_id"`
		TenantID   string `json:"tenant_id"`
	}
	route := scope.Route
	if route == "" {
		switch scope.Kind {
		case StopScopeSession, StopScopeSessionSubtree:
			route = "session"
		case StopScopeRun, StopScopeRootRun:
			route = "run"
		case StopScopeTenant:
			route = "tenant"
		default:
			route = scope.Kind
		}
	}
	raw, _ := json.Marshal(scopeHashInput{
		Route:      route,
		ScopeKind:  scope.Kind,
		ResourceID: scope.ResourceID.String(),
		TenantID:   tenantID.String(),
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ValidateTaskIdempotencyKey validates a caller-supplied task-card idempotency
// key: it must be non-empty and at most 200 characters. An empty key means "no
// caller idempotency" and is accepted; a whitespace-only key is rejected
// instead of silently collapsing.
func ValidateTaskIdempotencyKey(key string) error {
	if key == "" {
		return nil
	}
	if len([]rune(key)) > 200 {
		return ErrTaskIdempotencyKeyInvalid
	}
	trimmed := true
	for _, r := range key {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			trimmed = false
			break
		}
	}
	if trimmed {
		return ErrTaskIdempotencyKeyInvalid
	}
	return nil
}
