package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RunStatus values. RunQueued is the session/placement queue's waiting state:
// the row is durable, it holds no group/tenant slot, and the kernel's claim
// predicate never matches it. RunCanceling/RunCanceled are the durable stop
// lifecycle states (Alpha zero compatibility: old "cancelled" is read-side only).
const (
	RunQueued    = "queued"
	RunPending   = "pending"
	RunRunning   = "running"
	RunCanceling = "canceling"
	RunCanceled  = "canceled"
	RunDone      = "done"
	RunFailed    = "failed"
)

// Run is the legacy session-head projection of the durable Run row (the
// event log remains the truth; the Run tracks who is executing and how far it
// has read). New coordinate code uses RunRecord/RunAttemptRecord instead.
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

// EnqueueRun marks a session as having work. A non-terminal head is left alone;
// an absent or terminal head gets one fresh pending Run (with its session task
// card ensured) so a repair enqueue after a committed input cannot strand work.
// The session row is locked first (epoch -> session order), so this statement
// serializes with external-session promotion and Run creation. An external
// session is refused before anything is written; a missing session returns
// ErrNoSession.
func (s *Store) EnqueueRun(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	err := s.withRunCreationTx(ctx, tenantID, sessionID, func(e *lcEngine, epoch int64, state *SessionRunState) error {
		if state.StateOwner == StateOwnerExternal {
			return ErrExternalSession
		}
		if state.HeadRunID != nil {
			head, err := e.getRun(ctx, *state.HeadRunID, false)
			if err != nil {
				return err
			}
			if !TerminalRunStatus(head.Status) {
				// A repair enqueue of a pending/running/queued/canceling head is a
				// no-op: placement promotion/finish owns that transition.
				return nil
			}
		}
		if state.SpawnState == SpawnStatePending {
			return ErrSpawnAttachRequired
		}
		card, err := e.findOrCreateSessionCardLocked(ctx, *state, "")
		if err != nil {
			return err
		}
		// A bare enqueue queues work; only an edge commit marks the input unread.
		_, err = e.createRunLocked(ctx, CreateRunRequest{
			TenantID: tenantID, SessionID: sessionID, TaskID: card.TaskID,
			Kind: RunKindUserTurn, PendingInput: false,
		}, epoch, state)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: enqueue run: %w", err)
	}
	return nil
}

// ClaimRun atomically leases one runnable head Run (legacy queue reader).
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
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		run, err := s.claimLegacyRunPG(ctx, lease)
		if err == nil {
			return run, nil
		}
		if errors.Is(err, ErrNoRun) {
			return Run{}, err
		}
		if !lifecycleRetryable(err) {
			return Run{}, err
		}
		lastErr = err
		time.Sleep(lifecycleBackoff(attempt))
	}
	return Run{}, lastErr
}

func (s *Store) claimLegacyRunPG(ctx context.Context, lease time.Duration) (Run, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback(ctx)
	var (
		tenantID, sessionID, runID uuid.UUID
		prevStatus                 string
		attempts                   int
		cursor                     int64
		lastError                  string
	)
	err = tx.QueryRow(ctx,
		`SELECT r.tenant_id, r.run_id, r.session_id, r.status, r.attempt_count,
		        r.cursor_seq, COALESCE(r.last_error, '')
		   FROM runs r
		   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                  AND s.head_run_id = r.run_id
		  WHERE s.state_owner <> 'external'
		    AND NOT EXISTS (SELECT 1 FROM run_cancels c
		                     WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id)
		    AND (r.status = 'pending'
		         OR (r.status = 'running' AND NOT EXISTS (
		             SELECT 1 FROM run_attempts a
		              WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                AND a.status IN ('running', 'canceling')
		                AND a.lease_until IS NOT NULL AND a.lease_until > now())))
		  ORDER BY r.updated_at, r.run_id
		  LIMIT 1
		  FOR UPDATE OF r SKIP LOCKED`).
		Scan(&tenantID, &runID, &sessionID, &prevStatus, &attempts, &cursor, &lastError)
	if errors.Is(err, ErrNotFound) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: claim run candidate: %w", err)
	}
	now := time.Now().UTC()
	until := now.Add(lease)
	// Takeover terminalizes the expired active attempt before the new attempt is
	// inserted (one-active-attempt partial unique + historical audit).
	if _, err := tx.Exec(ctx,
		`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
		        lease_until = NULL, ended_at = $3
		  WHERE tenant_id = $1 AND run_id = $2 AND status IN ('running', 'canceling')`,
		tenantID, runID, now); err != nil {
		return Run{}, fmt.Errorf("store: claim run abandon: %w", err)
	}
	tag, err := tx.Exec(ctx,
		`UPDATE runs SET status = 'running', attempt_count = attempt_count + 1,
		        updated_at = $3
		  WHERE tenant_id = $1 AND run_id = $2
		    AND status IN ('pending', 'running')`,
		tenantID, runID, now)
	if err != nil {
		return Run{}, fmt.Errorf("store: claim run update: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return Run{}, ErrNoRun
	}
	var epoch int64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(lease_epoch), 0) + 1 FROM run_attempts
		  WHERE tenant_id = $1 AND run_id = $2`, tenantID, runID).Scan(&epoch); err != nil {
		return Run{}, fmt.Errorf("store: claim run epoch: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO run_attempts (tenant_id, attempt_id, run_id, owner, lease_epoch,
		        status, lease_until, started_at)
		 VALUES ($1, $2, $3, 'legacy', $4, 'running', $5, $6)`,
		tenantID, uuid.New(), runID, epoch, until, now); err != nil {
		return Run{}, fmt.Errorf("store: claim run attempt: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, fmt.Errorf("store: claim run commit: %w", err)
	}
	return Run{
		TenantID: tenantID, SessionID: sessionID, Status: RunRunning,
		LeaseUntil: &until, Attempts: attempts + 1, CursorSeq: cursor,
		LastError: lastError, Reclaimed: prevStatus == RunRunning,
	}, nil
}

// ErrNoRun means there is no claimable run right now.
var ErrNoRun = errors.New("store: no claimable run")

// ErrStaleRun means FinishRun's expected attempt no longer owns the row: a
// newer attempt has taken over after lease expiry, or the run already reached a
// terminal state. The caller must not treat this as a run outcome.
var ErrStaleRun = errors.New("store: stale run attempt")

// RenewLease extends a running run's active attempt lease.
//
// Deprecated: retired from the production path (kernel.LeaseManager.Renew owns
// lease renewal). Kept for legacy callers and tests only.
func (s *Store) RenewLease(ctx context.Context, tenantID, sessionID uuid.UUID, lease time.Duration) error {
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return nil
		}
		if err != nil {
			return err
		}
		if state.HeadRunID == nil {
			return nil
		}
		now := time.Now().UTC()
		uq := fmt.Sprintf(`UPDATE run_attempts SET lease_until = %s
			WHERE tenant_id = %s AND run_id = %s AND status = 'running'`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		if _, err := e.tx.Exec(ctx, uq, e.d.timeArg(now.Add(lease)),
			e.d.uuidArg(tenantID), e.d.uuidArg(*state.HeadRunID)); err != nil {
			return err
		}
		return nil
	})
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
// expectedAttempts is the attempts value returned by ClaimRun. The guarded write
// requires status='running' AND attempt_count=expectedAttempts, so a zombie
// attempt whose lease was taken over (or whose run already finished) cannot
// overwrite a newer state; that case returns ErrStaleRun.
//
// Deprecated: retired from the production path (kernel.LeaseManager.Finish).
func (s *Store) FinishRun(ctx context.Context, tenantID, sessionID uuid.UUID, cursor int64, runErr error, maxAttempts, expectedAttempts int) (string, error) {
	return s.FinishRunAfter(ctx, tenantID, sessionID, cursor, cursor, runErr, maxAttempts, expectedAttempts)
}

// FinishRunAfter is FinishRun with an explicit read-through watermark: input
// committed after it (a user.message with a higher seq) was not seen by the run
// and keeps the row pending.
func (s *Store) FinishRunAfter(ctx context.Context, tenantID, sessionID uuid.UUID, cursor, readThrough int64, runErr error, maxAttempts, expectedAttempts int) (string, error) {
	if readThrough <= 0 || readThrough > cursor {
		readThrough = cursor
	}
	status := RunDone
	lastError := ""
	if runErr != nil {
		lastError = runErr.Error()
		status = RunPending
		if maxAttempts > 0 && expectedAttempts >= maxAttempts {
			status = RunFailed
		}
	}
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return fmt.Errorf("%w: run not found", ErrStaleRun)
		}
		if err != nil {
			return err
		}
		runID := state.HeadRunID
		if runID == nil {
			runID = state.LastRunID
		}
		if runID == nil {
			return fmt.Errorf("%w: run not found", ErrStaleRun)
		}
		run, err := e.getRun(ctx, *runID, true)
		if errors.Is(err, ErrRunNotFound) {
			return fmt.Errorf("%w: run not found", ErrStaleRun)
		}
		if err != nil {
			return err
		}
		if run.Status != RunStatusRunning || run.AttemptCount != expectedAttempts {
			return fmt.Errorf("%w: have status=%s attempts=%d, want running attempts=%d",
				ErrStaleRun, run.Status, run.AttemptCount, expectedAttempts)
		}
		if runErr == nil {
			var more int64
			probe := fmt.Sprintf(`SELECT CASE WHEN EXISTS (SELECT 1 FROM events
				WHERE tenant_id = %s AND session_id = %s AND seq > %s AND kind = 'user.message') THEN 1 ELSE 0 END`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if err := e.tx.QueryRow(ctx, probe, e.d.uuidArg(tenantID), e.d.uuidArg(sessionID),
				readThrough).Scan(&more); err != nil {
				return fmt.Errorf("store: check pending input: %w", err)
			}
			if more != 0 {
				status = RunPending
			}
		}
		now := time.Now().UTC()
		uq := fmt.Sprintf(`UPDATE runs SET status = %s,
			cursor_seq = CASE WHEN cursor_seq > %s THEN cursor_seq ELSE %s END,
			last_error = NULLIF(%s, ''), updated_at = %s
			WHERE tenant_id = %s AND run_id = %s
			  AND status = 'running' AND attempt_count = %s`,
			e.d.p(1), e.d.p(2), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7))
		tag, err := e.tx.Exec(ctx, uq, status, cursor, lastError, e.d.timeArg(now),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID), expectedAttempts)
		if err != nil {
			return fmt.Errorf("store: finish run: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: have status=%s attempts=%d, want running attempts=%d",
				ErrStaleRun, run.Status, run.AttemptCount, expectedAttempts)
		}
		attemptStatus := AttemptStatusSettled
		if runErr != nil {
			if status == RunFailed {
				attemptStatus = AttemptStatusFailed
			} else {
				attemptStatus = AttemptStatusFailed
			}
		}
		ua := fmt.Sprintf(`UPDATE run_attempts SET status = %s, outcome = %s,
			lease_until = NULL, ended_at = %s
			WHERE tenant_id = %s AND run_id = %s
			  AND status IN ('running', 'canceling')`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
		if _, err := e.tx.Exec(ctx, ua, attemptStatus, attemptStatus, e.d.timeArg(now),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return fmt.Errorf("store: finish run attempt: %w", err)
		}
		if TerminalRunStatus(status) {
			if err := e.promoteHeadLocked(ctx, &state, "finish_terminal"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return status, nil
}

// GetRun reads the session's current head Run projection (falling back to
// last_run_id when the head pointer was cleared on terminal promotion). It maps
// the durable Run/RunAttempt fields into the legacy Run shape.
func (s *Store) GetRun(ctx context.Context, tenantID, sessionID uuid.UUID) (Run, error) {
	var out Run
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return ErrNoRun
		}
		if err != nil {
			return err
		}
		runID := state.HeadRunID
		if runID == nil {
			runID = state.LastRunID
		}
		if runID == nil {
			return ErrNoRun
		}
		run, err := e.getRun(ctx, *runID, false)
		if errors.Is(err, ErrRunNotFound) {
			return ErrNoRun
		}
		if err != nil {
			return err
		}
		out = Run{
			TenantID: run.TenantID, SessionID: run.SessionID, Status: run.Status,
			Attempts: run.AttemptCount, CursorSeq: run.CursorSeq, LastError: run.LastError,
		}
		// The active attempt's lease is the legacy LeaseUntil projection.
		lq := fmt.Sprintf(`SELECT lease_until FROM run_attempts
			WHERE tenant_id = %s AND run_id = %s AND status IN ('running', 'canceling')
			ORDER BY lease_epoch DESC, attempt_id DESC LIMIT 1`,
			e.d.p(1), e.d.p(2))
		var leaseRaw any
		err = e.tx.QueryRow(ctx, lq, e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)).Scan(&leaseRaw)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil {
			out.LeaseUntil = e.scanNullTime(leaseRaw)
		}
		return nil
	})
	if errors.Is(err, ErrNoRun) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: get run: %w", err)
	}
	return out, nil
}
