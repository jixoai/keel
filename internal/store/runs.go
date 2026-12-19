package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RunStatus values. RunQueued is the placement queue's waiting state: the row
// is durable, it holds no group/tenant slot, and the kernel's claim predicate
// never matches it. Only placement promotion turns it into pending.
const (
	RunQueued  = "queued"
	RunPending = "pending"
	RunRunning = "running"
	RunDone    = "done"
	RunFailed  = "failed"
)

// RunScope is one tenant/session run identity. The stop supervisor uses it to
// enumerate queued/pending/running roots without loading the run row.
//
// AttemptID is a durable version token derived from the row's status, attempt,
// cursor and update instant. It is not the worker's random attempt UUID: the
// stop sweep compares it on confirmation so a newer run in the same session is
// never mistaken for the pre-stop attempt.
type RunScope struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	AttemptID string
	// RunGeneration is the durable logical-run generation. A queued->running
	// claim keeps it; a new enqueue/requeue changes it. The stop sweep uses it
	// for confirmation, while AttemptID is the per-attempt version.
	RunGeneration int64
	// AttemptAutomatic marks a retry/requeue/settle-to-pending/takeover origin.
	AttemptAutomatic bool
	// UpdatedAt is the durable row update time. The Desk stop supervisor compares
	// it with the latch time to distinguish a pre-stop queued row from a row
	// created after the latch.
	UpdatedAt time.Time
}

// ListNonTerminalRunScopes lists every queued/pending/running run for one
// tenant. It is the stop supervisor's durable snapshot: a queued Captain/Team
// root must be canceled before it starts after a Desk takeover/stop. The
// placement queue's "queued" state is included deliberately.
func (s *Store) ListNonTerminalRunScopes(ctx context.Context, tenantID uuid.UUID) ([]RunScope, error) {
	if tenantID == uuid.Nil {
		return nil, errors.New("store: tenant id is required")
	}
	if s.sqlite != nil {
		return s.sqlite.listNonTerminalRunScopes(ctx, tenantID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT session_id, run_generation, attempt_automatic, updated_at
		  FROM runs
		 WHERE tenant_id = $1
		   AND status IN ('queued', 'pending', 'running')
		 ORDER BY updated_at ASC`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list non-terminal run scopes: %w", err)
	}
	defer rows.Close()
	out := make([]RunScope, 0, 16)
	for rows.Next() {
		var (
			sessionID  uuid.UUID
			generation int64
			automatic  bool
			updatedAt  time.Time
		)
		if err := rows.Scan(&sessionID, &generation, &automatic, &updatedAt); err != nil {
			return nil, fmt.Errorf("store: scan non-terminal run scope: %w", err)
		}
		out = append(out, RunScope{
			TenantID:         tenantID,
			SessionID:        sessionID,
			AttemptID:        fmt.Sprintf("%d", generation),
			RunGeneration:    generation,
			AttemptAutomatic: automatic,
			UpdatedAt:        updatedAt,
		})
	}
	return out, rows.Err()
}

// CancelRunAttempt durably cancels a queued/pending run only when its
// run_generation still matches the frozen stop target. It returns
// (cancelled, finalStatus, err); a generation mismatch means the target was
// replaced and is terminal for the caller's purpose.
func (s *Store) CancelRunAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, generation int64, reason string) (bool, string, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, "", ErrNoSession
	}
	if reason == "" {
		reason = "cancelled"
	}
	if s.sqlite != nil {
		return s.sqlite.cancelRunAttempt(ctx, tenantID, sessionID, generation, reason)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE runs
		   SET status = 'failed', last_error = $4, lease_until = NULL, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2 AND run_generation = $3
		   AND status IN ('queued', 'pending')`,
		tenantID, sessionID, generation, reason)
	if err != nil {
		return false, "", fmt.Errorf("store: cancel run attempt: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return true, "failed", nil
	}
	run, err := s.GetRun(ctx, tenantID, sessionID)
	if errors.Is(err, ErrNoRun) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("store: read run attempt: %w", err)
	}
	var currentGeneration int64
	if err := s.pool.QueryRow(ctx,
		`SELECT run_generation FROM runs WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&currentGeneration); err != nil {
		if errors.Is(err, ErrNoRun) {
			return false, "", nil
		}
		return false, "", fmt.Errorf("store: read run generation: %w", err)
	}
	if currentGeneration != generation {
		return false, run.Status, nil
	}
	return false, run.Status, nil
}

// Run is a session's execution state. One row per session; the event log remains
// the truth, the run only tracks who is executing and how far it has read.
type Run struct {
	TenantID   uuid.UUID
	SessionID  uuid.UUID
	Status     string
	LeaseUntil *time.Time
	Attempts   int
	CursorSeq  int64
	LastError  string
	// Reclaimed is true when this claim took over a row whose lease had
	// expired (the previous owner crashed or lost its heartbeat).
	Reclaimed bool
}

// EnqueueRun marks a session as having work. A run already executing is left
// alone; its finish path re-enqueues if newer user events arrived meanwhile. A
// queued run stays queued: the placement queue owns its promotion, so a repair
// enqueue after a committed input must not turn it into a claimable pending row.
//
// The session row is locked first (lock order sessions -> runs), so this
// statement serializes with CreateExternalSession/UpsertExternalSession, whose
// promotion transaction holds the same row: without the lock the insert below
// reads the pre-promotion snapshot (MVCC) and queues a run for a session that
// is becoming external. An external session is refused before anything is
// written; a missing session returns ErrNoSession.
func (s *Store) EnqueueRun(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if s.sqlite != nil {
		return s.sqlite.enqueueRun(ctx, tenantID, sessionID)
	}
	err := retryTxBudget(ctx, 10, func() error {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		var stateOwner string
		err = tx.QueryRow(ctx,
			`SELECT COALESCE(state_owner, 'keel') FROM sessions
			 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
			tenantID, sessionID).Scan(&stateOwner)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		if stateOwner == StateOwnerExternal {
			return ErrExternalSession
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO runs (tenant_id, session_id, status, run_generation, attempt_automatic, run_generation_assigned, run_wake_generation)
			 VALUES ($1, $2, 'pending', 1, false, false, 0)
			 ON CONFLICT (tenant_id, session_id) DO UPDATE
			 SET status = CASE WHEN runs.status = 'running' THEN 'running'
			                   WHEN runs.status = 'queued' THEN 'queued'
			                   ELSE 'pending' END,
			     run_generation = CASE
			         WHEN runs.status IN ('done', 'failed') THEN runs.run_generation + 1
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input
			              AND (runs.run_wake_generation < runs.run_generation OR NOT runs.run_generation_assigned)
			             THEN runs.run_generation + 1
			         ELSE runs.run_generation END,
			     run_generation_assigned = CASE
			         WHEN runs.status IN ('done', 'failed') THEN true
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input
			              AND (runs.run_wake_generation < runs.run_generation OR NOT runs.run_generation_assigned)
			             THEN true
			         ELSE runs.run_generation_assigned END,
			     run_wake_generation = CASE
			         WHEN runs.status IN ('done', 'failed') THEN runs.run_generation + 1
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input
			              AND (runs.run_wake_generation < runs.run_generation OR NOT runs.run_generation_assigned)
			             THEN runs.run_generation + 1
			         ELSE runs.run_wake_generation END,
			     attempt_automatic = CASE
			         WHEN runs.status IN ('done', 'failed') THEN false
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input
			              AND (runs.run_wake_generation < runs.run_generation OR NOT runs.run_generation_assigned)
			             THEN false
			         ELSE runs.attempt_automatic END,
			     updated_at = now()`,
			tenantID, sessionID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return fmt.Errorf("store: enqueue run: %w", err)
	}
	return nil
}

// ClaimRun atomically leases one runnable session. The lease bounds how long a
// dead process can block the session before another worker takes over.
//
// Deprecated: retired from the production path (contract-kernel W1: the worker
// claims through kernel.LeaseManager instead). This method does not take the
// session row lock and issues no fencing token, so a claim made here is
// invisible to owner-scoped commits. It remains for legacy readers and tests
// that only need the queue semantics; do not add new callers.
func (s *Store) ClaimRun(ctx context.Context, lease time.Duration) (Run, error) {
	if s.sqlite != nil {
		return s.sqlite.claimRun(ctx, lease)
	}
	var (
		r              Run
		previousStatus string
	)
	err := retryTxBudget(ctx, 6, func() error {
		r = Run{}
		previousStatus = ""
		return s.pool.QueryRow(ctx,
			`WITH candidate AS (
			   SELECT tenant_id, session_id, status AS previous_status
			   FROM runs r
			   WHERE (r.status = 'pending'
			      OR (r.status = 'running' AND (r.lease_until IS NULL OR r.lease_until < now())))
			     -- Fail closed for external sessions without locking their rows: this
			     -- legacy path only reads the mark, and the EXISTS avoids adding a
			     -- second table to the FOR UPDATE SKIP LOCKED lock set.
			     AND EXISTS (SELECT 1 FROM sessions s
			                 WHERE s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			                   AND s.state_owner <> 'external')
			   ORDER BY r.updated_at
			   LIMIT 1
			   FOR UPDATE SKIP LOCKED)
			 UPDATE runs SET status = 'running',
			                lease_until = now() + $1::interval,
			                attempts = attempts + 1,
			                updated_at = now()
			 FROM candidate
			 WHERE runs.tenant_id = candidate.tenant_id
			   AND runs.session_id = candidate.session_id
			 RETURNING runs.tenant_id, runs.session_id, runs.status, runs.lease_until,
			           runs.attempts, runs.cursor_seq, COALESCE(runs.last_error, ''),
			           candidate.previous_status`,
			lease.String()).
			Scan(&r.TenantID, &r.SessionID, &r.Status, &r.LeaseUntil, &r.Attempts, &r.CursorSeq, &r.LastError, &previousStatus)
	})
	if errors.Is(err, ErrNotFound) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: claim run: %w", err)
	}
	r.Reclaimed = previousStatus == RunRunning
	return r, nil
}

// ErrNoRun means there is no claimable run right now.
var ErrNoRun = errors.New("store: no claimable run")

// ErrStaleRun means FinishRun's expected attempt no longer owns the row: a
// newer attempt has taken over after lease expiry, or the run already reached a
// terminal state. The caller must not treat this as a run outcome.
var ErrStaleRun = errors.New("store: stale run attempt")

// RenewLease extends a running run's lease.
//
// Deprecated: retired from the production path (kernel.LeaseManager.Renew owns
// lease renewal, and the lease authority lives on the session row). Kept for
// legacy callers and tests only.
func (s *Store) RenewLease(ctx context.Context, tenantID, sessionID uuid.UUID, lease time.Duration) error {
	if s.sqlite != nil {
		return s.sqlite.renewLease(ctx, tenantID, sessionID, lease)
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE runs SET lease_until = now() + $3::interval, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2 AND status = 'running'`,
		tenantID, sessionID, lease.String())
	if err != nil {
		return fmt.Errorf("store: renew lease: %w", err)
	}
	return nil
}

// FinishRun records the outcome and returns the committed status. If newer user
// events arrived while the run was executing, or the error is retryable and the
// attempt budget is not exhausted, the row goes back to pending so a worker
// picks it up again. Callers must use the returned status for terminal metrics:
// a failed attempt that stays pending is not a finished run.
//
// The "newer input" probe uses the reported cursor as the read-through
// watermark. Callers that know the load high-water mark (Runner.RunWithWatermark)
// must use FinishRunAfter instead: a run's own commits advance the cursor past
// input that arrived mid-run and was never read, and probing on the cursor
// would strand that input.
//
// expectedAttempts is the attempts value returned by ClaimRun. The UPDATE is
// guarded by status='running' AND attempts=expectedAttempts, so a zombie attempt
// whose lease was taken over (or whose run already finished) cannot overwrite a
// newer state; that case returns ErrStaleRun.
//
// Deprecated: retired from the production path (kernel.LeaseManager.Finish
// settles a run under the session lock and rejects stale fencing tokens; the
// outcome policy is mirrored by kernel.finishStatus). Kept for legacy callers
// and tests only.
func (s *Store) FinishRun(ctx context.Context, tenantID, sessionID uuid.UUID, cursor int64, runErr error, maxAttempts, expectedAttempts int) (string, error) {
	return s.FinishRunAfter(ctx, tenantID, sessionID, cursor, cursor, runErr, maxAttempts, expectedAttempts)
}

// FinishRunAfter is FinishRun with an explicit read-through watermark: the
// highest committed sequence the run's transcript was built from. Input
// committed after it (a user.message with a higher seq) was not seen by the run
// and forces the row back to pending, even though the run's own later commits
// pushed the cursor further. readThrough <= 0 (or > cursor) falls back to the
// cursor, which is the legacy behavior.
func (s *Store) FinishRunAfter(ctx context.Context, tenantID, sessionID uuid.UUID, cursor, readThrough int64, runErr error, maxAttempts, expectedAttempts int) (string, error) {
	if readThrough <= 0 || readThrough > cursor {
		readThrough = cursor
	}
	if s.sqlite != nil {
		return s.sqlite.finishRunAfter(ctx, tenantID, sessionID, cursor, readThrough, runErr, maxAttempts, expectedAttempts)
	}
	status := RunDone
	lastError := ""
	if runErr != nil {
		lastError = runErr.Error()
		status = RunPending
		if maxAttempts > 0 && expectedAttempts >= maxAttempts {
			status = RunFailed
		}
	} else {
		var more bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM events
			                WHERE tenant_id=$1 AND session_id=$2 AND seq > $3 AND kind='user.message')`,
			tenantID, sessionID, readThrough).Scan(&more); err != nil {
			return "", fmt.Errorf("store: check pending input: %w", err)
		}
		if more {
			status = RunPending
		}
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE runs SET status=$3, cursor_seq=GREATEST(cursor_seq, $4),
		                last_error=NULLIF($5,''), lease_until=NULL, updated_at=now()
		 WHERE tenant_id=$1 AND session_id=$2
		   AND status='running' AND attempts=$6`,
		tenantID, sessionID, status, cursor, lastError, expectedAttempts)
	if err != nil {
		return "", fmt.Errorf("store: finish run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var currentStatus string
		var currentAttempts int
		err := s.pool.QueryRow(ctx,
			`SELECT status, attempts FROM runs WHERE tenant_id=$1 AND session_id=$2`,
			tenantID, sessionID).Scan(&currentStatus, &currentAttempts)
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("%w: run not found", ErrStaleRun)
		}
		if err != nil {
			return "", fmt.Errorf("store: finish run: inspect stale row: %w", err)
		}
		return "", fmt.Errorf("%w: have status=%s attempts=%d, want running attempts=%d",
			ErrStaleRun, currentStatus, currentAttempts, expectedAttempts)
	}
	return status, nil
}

// GetRun reads a session's run row (for tests and status endpoints).
func (s *Store) GetRun(ctx context.Context, tenantID, sessionID uuid.UUID) (Run, error) {
	if s.sqlite != nil {
		return s.sqlite.getRun(ctx, tenantID, sessionID)
	}
	var r Run
	err := s.pool.QueryRow(ctx,
		`SELECT tenant_id, session_id, status, lease_until, attempts, cursor_seq, COALESCE(last_error,'')
		 FROM runs WHERE tenant_id=$1 AND session_id=$2`, tenantID, sessionID).
		Scan(&r.TenantID, &r.SessionID, &r.Status, &r.LeaseUntil, &r.Attempts, &r.CursorSeq, &r.LastError)
	if errors.Is(err, ErrNotFound) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: get run: %w", err)
	}
	return r, nil
}
