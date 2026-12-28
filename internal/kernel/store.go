package kernel

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// LogStore is the narrow persistence seam of the contract kernel.
//
// Three implementations exist: MemStore (in-memory fake used by tests and by
// nothing else), PGStore (PostgreSQL, built on the same pool as internal/store)
// and SQLiteStore (one file per tenant, whose cross-file claim
// is an explicit catalog fan-out). The seam deliberately exposes no raw table
// handle: the only way to append an event is Append on a SessionTxn, and the
// only way to obtain one is BeginSession, which takes the session's
// linearization lock.
//
// The session is the single linearization point: BeginSession, ClaimLease,
// RenewLease, FinishLease and ReleaseLease all take the session row lock before
// touching anything else, which is also the lock sequence allocation takes. The
// implementation MUST keep the fixed lock order sessions -> runs, so a claim
// and a finish can never deadlock.
//
// A plugin never sees a LogStore, a SessionTxn, or store.Store. The service
// graph injects Committer / Reader / LeaseManager instead (see README.md).
type LogStore interface {
	// BeginSession opens the session's write transaction. It fails with
	// ErrNotFound when (tenant, session) does not exist, so a write to another
	// tenant's session is indistinguishable from a write to a missing one.
	//
	// The returned transaction holds the per-session write lock: every read it
	// serves is consistent with the append it authorizes, and concurrent claims
	// or finishes cannot interleave between validation and append.
	BeginSession(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionTxn, error)

	// LoadEvents returns up to limit events with seq > afterSeq, in order.
	// An empty page is checked against the session row: ErrNotFound means the
	// (tenant, session) pair does not exist.
	LoadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error)

	// LoadEventsReverse returns up to limit events with seq < beforeSeq, in
	// ascending seq order (beforeSeq <= 0 means "from the newest row"). It is
	// the reverse cursor counterpart of LoadEvents used by the turn-aligned
	// range read (jixoai/keel#681); a foreign or missing session answers
	// ErrNotFound when the page is empty, exactly like LoadEvents.
	LoadEventsReverse(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64, limit int) ([]Event, error)

	// LoadTurnBoundaries returns up to limit user.message seqs in ascending
	// order. afterSeq (> 0) and beforeSeq (> 0) bound the search strictly;
	// reverse selects the newest-first scan (returned ascending). The
	// user.message boundary is the chat surface's turn identity, so the
	// turn-aligned range read finds page edges without scanning payloads.
	LoadTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq, beforeSeq int64, limit int, reverse bool) ([]int64, error)

	// --- bounded read facts (issue #680) ---------------------------------
	// Every method below answers from an indexed query or a narrow kind page;
	// none builds a full []Event slice of the session log. A foreign or missing
	// session answers ErrNotFound exactly like LoadEvents.

	// LatestEventSeq returns the newest committed seq, or 0 for an empty session.
	LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)
	// EventAt returns the event at seq. found=false when the session exists but
	// has no row at that sequence.
	EventAt(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (Event, bool, error)
	// LastEventOfKind returns the newest event of kind, if any.
	LastEventOfKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (Event, bool, error)
	// HasEventKind reports whether the session carries any event of kind.
	HasEventKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (bool, error)
	// CountEventsOfKindAfter counts events of kind with seq > afterSeq.
	CountEventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64) (int64, error)
	// EventsOfKindAfter returns up to limit events of kind with seq > afterSeq,
	// ascending.
	EventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64, limit int) ([]Event, error)
	// ExistsEventKindBetween reports whether an event of kind exists with
	// afterSeq < seq and (beforeSeq <= 0 || seq < beforeSeq).
	ExistsEventKindBetween(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq, beforeSeq int64) (bool, error)
	// UnreadInputs computes the input-consumption fold in SQL.
	UnreadInputs(ctx context.Context, tenantID, sessionID uuid.UUID, readWatermark int64) (UnreadInputState, error)
	// LatestSelection returns the selection fact of the newest input that
	// carries a non-null selection.
	LatestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error)
	// LatestAssistantAnswerSeq returns the newest assistant.message seq that is
	// not a terminal failure (stopReason error/aborted), or 0 when none exists.
	LatestAssistantAnswerSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)
	// CompactionsByRequest returns compaction events carrying requestID,
	// newest-first, bounded by beforeSeq (<=0 means no bound) and limit.
	CompactionsByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, beforeSeq int64, limit int) ([]Event, error)

	// --- durable streaming drafts (issue #680) ----------------------------
	// Draft rows are bounded streaming chunks keyed by attempt; they are never
	// visible in the transcript, checkpoints or SSE replay.

	// AppendDraft stores one draft chunk.
	AppendDraft(ctx context.Context, tenantID, sessionID uuid.UUID, chunk DraftChunk) error
	// DeleteDraftAttempt removes every chunk of one attempt.
	DeleteDraftAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string) (int64, error)
	// DeleteDraftAttemptsExcept removes chunks of every attempt except keep.
	DeleteDraftAttemptsExcept(ctx context.Context, tenantID, sessionID uuid.UUID, keep string) (int64, error)
	// ListDraft returns one attempt's chunks in sequence order, bounded by limit.
	ListDraft(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string, limit int) ([]DraftChunk, error)
	// PruneDrafts deletes the oldest chunks until the session's total draft
	// bytes are within maxBytes.
	PruneDrafts(ctx context.Context, tenantID, sessionID uuid.UUID, maxBytes int64) (int64, error)

	// TaskLedgerSeq returns the newest committed task.* sequence below
	// beforeSeq (beforeSeq <= 0 means "no bound"), or 0 when the session has
	// none. It is the session-scoped indexed MAX the task projection's
	// staleness probe compares itself against (jixoai/keel#137); a foreign or
	// missing session answers ErrNotFound, the same boundary LoadEvents
	// carries.
	TaskLedgerSeq(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int64, error)

	// SaveCheckpoint stores a compaction projection keyed by the compaction
	// event's seq. A replay of the same compaction updates the row instead of
	// inserting a second one. The requestId of a manual compaction is an
	// additional idempotency key: a second save with the same non-empty
	// requestId must not create a second projection.
	SaveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error

	// LoadCheckpoint returns the newest checkpoint projection of the session.
	// found=false means the event log is the only projection available.
	LoadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error)

	// CheckpointByRequest resolves a manual-compaction requestId to the
	// projection it produced. found=false means the request has not completed.
	CheckpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error)

	// PruneCheckpoints deletes old checkpoint projections (never events) and
	// reports how many rows it removed. The newest projection is always kept.
	PruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, req PruneRequest) (int64, error)

	// PruneCheckpointRequests bounds the manual-compaction idempotency ledger
	// independently of projection rows. It reports how many rows it removed;
	// `events` and `checkpoints` are untouched.
	PruneCheckpointRequests(ctx context.Context, tenantID, sessionID uuid.UUID, req CheckpointRequestPruneRequest) (int64, error)

	// SaveCompactionTask upserts one compaction task's recovery checkpoint
	// keyed by its request ID. It is not a transcript and never replaces the
	// event log or the checkpoint projection.
	SaveCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, checkpoint CompactionTaskCheckpoint) error

	// LoadCompactionTask returns a task's checkpoint. found=false means no task
	// with that request ID is in flight.
	LoadCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (CompactionTaskCheckpoint, bool, error)

	// ListCompactionTasks returns every in-flight task of one session.
	ListCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID) ([]CompactionTaskCheckpoint, error)

	// DeleteCompactionTask removes a finished (or abandoned) task checkpoint.
	DeleteCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) error

	// PruneCompactionTasks bounds the number of task rows per session, keeping
	// the newest MaxTasks. It never touches events or checkpoint projections.
	PruneCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID, req CompactionTaskPruneRequest) (int64, error)

	// FindDedupe looks up one committed event by its namespaced dedupe key
	// without taking the session write lock (the Lookup path is read-only).
	FindDedupe(ctx context.Context, tenantID, sessionID uuid.UUID, key string) (Event, bool, error)

	// SessionExists reports whether the (tenant, session) pair exists.
	SessionExists(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error)

	// ClaimLease claims any runnable run (runs.status='pending', or 'running'
	// with an expired lease) and issues a new fencing token: it locks the
	// candidate's session row, increments the epoch there, then mirrors the
	// claim onto the run row. ErrNoRunnable when nothing is claimable.
	ClaimLease(ctx context.Context, owner string, ttl time.Duration) (Lease, error)

	// ClaimScope claims one specific session. It fails with ErrNotFound when
	// the session has no run row, ErrLeaseHeld when a live lease is held, and
	// ErrNoRunnable when the run is not claimable (done/failed).
	ClaimScope(ctx context.Context, scope Scope, owner string, ttl time.Duration) (Lease, error)

	// RenewLease extends a live lease with a conditional update on owner+epoch
	// in the session row. Rejections: ErrNotFound, ErrLeaseLost, ErrStaleEpoch
	// (owner or epoch mismatch), ErrLeaseExpired.
	RenewLease(ctx context.Context, lease Lease, ttl time.Duration) (Lease, error)

	// FinishLease settles a claimed run: holding the session row lock it
	// validates the token against the authority, applies the same outcome
	// policy as store.FinishRun (done / re-queued / failed) and clears the
	// lease. A stale owner's finish is rejected so it cannot clear a newer
	// owner's lease or overwrite its run state. A backend that cannot persist
	// the run-loadout pin refuses a non-empty FinishRequest.Loadout with
	// storage.ErrUnsupported rather than dropping it.
	FinishLease(ctx context.Context, req FinishRequest) error

	// ReleaseLease gives a claim back without settling it: the lease is cleared
	// and the run returns to pending, under the same token guard as Finish.
	ReleaseLease(ctx context.Context, scope Scope, token OwnerToken) error

	// FindLease reads the session's fencing state for audits and handoff
	// queries. Live/Found follow the adapter's clock.
	FindLease(ctx context.Context, scope Scope) (LeaseState, error)
}

// ExternalState is the session's external-session classification as read by a
// session transaction. StateOwner is StateOwnerKeel for a native session;
// Status is the external_status mark ("" for a native session).
type ExternalState struct {
	StateOwner string
	Status     string
}

// SessionTxn is one serialized session transaction. Reads and the staged
// append happen under the session write lock; Commit applies the append and
// releases the lock, Rollback discards it. Rollback is always safe to call.
type SessionTxn interface {
	// Lease reads the session's fencing state, taking the lock that serializes
	// this transaction against Claim / Renew / Finish on the same session.
	Lease(ctx context.Context) (LeaseState, error)

	// ExternalState reads the session's external-session classification: the
	// state_owner mark (StateOwnerKeel for a native session) and the
	// external_status mark ("" for a native session). It is read under the same
	// session lock as the append, so an external-scoped commit cannot race a
	// promotion or a close: one of the two orderings always wins cleanly.
	// NativeEdge commits use the same read for the mirror-image refusal.
	ExternalState(ctx context.Context) (ExternalState, error)

	// CheckOwnerFence verifies the owner-scoped commit still targets a live Run
	// under the session lock: status canceling/canceled or a run_cancels
	// tombstone refuses the append with ErrRunCanceled.
	CheckOwnerFence(ctx context.Context, token OwnerToken) error

	// Dedupe looks up a committed event by its namespaced dedupe key.
	Dedupe(ctx context.Context, key string) (Event, bool, error)

	// FindToolCall locates the committed assistant tool call with this id,
	// searching the whole session; the newest match wins. It is the pairing
	// check of a tool.result commit and it runs while the session write lock is
	// held, so implementations must keep it cheap: PGStore answers it with one
	// indexed lookup (schema/0002: the assistant-message scan index makes the
	// walk step only over assistant messages, the GIN index is the id-selective
	// alternative on large tables), MemStore with a reverse scan of the
	// in-memory log. See README.md for the recorded cost trade-off.
	FindToolCall(ctx context.Context, callID string) (ToolCallRef, bool, error)

	// InputFacts returns the ledger rows that decide pending-input state, in
	// seq order: user.message (the submission), assistant.message (the
	// consumption fact carried in inputSeqs), input.edit and input.withdraw.
	// It is read under the session lock, so the freeze decision it backs cannot
	// race the append it authorizes.
	InputFacts(ctx context.Context) ([]PendingInputFact, error)

	// HasInputEdit reports whether the session carries any input.edit fact.
	// Freezing is derived from these markers alone, so an assistant commit on a
	// session with no edit can skip the full pending-input fold. It must be a
	// cheap existence probe (no payload transfer), because it runs under the
	// session lock on every assistant commit.
	HasInputEdit(ctx context.Context) (bool, error)

	// Append stages one event. The sequence is allocated by the store and only
	// materializes on Commit; a rolled-back transaction leaves no gap.
	//
	// An edge-scoped user.message also wakes the session's run row in the same
	// transaction: the client's input and the "there is work" signal commit
	// together, so a crash in the HTTP layer's bookkeeping cannot strand the
	// input. The wake keeps a running run running (its finish probe decides
	// whether the input needs another turn) and never touches an external
	// session.
	//
	// Implementations mark transient failures (deadlock, serialization, lock
	// unavailable) with markRetryable so Kernel.Commit can replay them.
	Append(ctx context.Context, kind EventKind, payload json.RawMessage, dedupeKey string) (int64, error)

	// AddBlobRefs records the blob ids the staged event references, after
	// Append allocated its sequence and before Commit. It runs inside the same
	// transaction as the append, so an event and its ref_count contribution are
	// one fact. The store ignores unknown, incomplete and cross-tenant blobs;
	// MemStore is a no-op (it has no durable blob table).
	AddBlobRefs(ctx context.Context, eventSeq int64, blobIDs []uuid.UUID) error

	// Commit applies the staged append.
	Commit(ctx context.Context) error

	// Rollback discards everything. It is idempotent and a no-op after Commit.
	Rollback(ctx context.Context) error
}
