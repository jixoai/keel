package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// Supervisor read/write surface (change keel-harness-v2, W12 recovery).
//
// These methods are the persistence seam of internal/supervisor. They add no
// table and no second source of truth: the head Run row is the queue's truth
// and the event log is the recovery truth (`resume.attempt`,
// `supervision.escalated`). The only write, ParkRun, reuses the existing
// resumable `failed` status so the explicit resume endpoint (RequeueRun)
// continues a parked run unchanged.

// SupervisorRun is one head run row as the supervisor reads it.
type SupervisorRun struct {
	TenantID   uuid.UUID
	SessionID  uuid.UUID
	Status     string
	Attempts   int
	LeaseUntil *time.Time
	CursorSeq  int64
	LastError  string
	UpdatedAt  time.Time
}

// SupervisorCursor is the keyset continuation of a supervisor scan. It matches
// the (updated_at, tenant_id, session_id) order, so pages cannot skip or repeat
// a row whose timestamp ties another.
type SupervisorCursor struct {
	UpdatedAt time.Time
	TenantID  uuid.UUID
	SessionID uuid.UUID
}

// supervisorFailedLookback bounds automatic resume of already-failed runs to
// recent history. Non-terminal runs are always scanned; an old failed run is
// not silently retried months later by a restart.
const supervisorFailedLookback = 24 * time.Hour

// ListSupervisorRuns returns one page of the head runs a supervisor scan may
// act on: every non-terminal row (pending/running) and failed rows that changed
// within the lookback. The scan is cross-tenant by design (it is the run
// queue's global reader, like the kernel's claim), so it uses the operator pool
// with its explicit tenant column. after=nil starts at the beginning; a full
// page is continued by passing the last row's SupervisorCursor.
func (s *Store) ListSupervisorRuns(ctx context.Context, limit int, after *SupervisorCursor) ([]SupervisorRun, error) {

	return s.sqlite.listSupervisorRuns(ctx, limit, after)

}

// ParkRun moves a pending or expired-running head row to the resumable failed
// status without settling an attempt. It is the durable "pending recovery" state
// for resume.mode=manual|never: no worker claims the row, and the explicit
// resume endpoint (RequeueRun accepts failed) continues it.
//
// A live lease is never touched: another process may be executing the run, and
// a policy flag must not kill work that is already in flight.
func (s *Store) ParkRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, fmt.Errorf("store: park run: tenant and session are required")
	}
	var parked bool
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: park run: %w", err)
		}
		if state.HeadRunID == nil {
			return nil
		}
		run, err := e.getRun(ctx, *state.HeadRunID, true)
		if errors.Is(err, ErrRunNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: park run: %w", err)
		}
		var tombstones int64
		if err := e.tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM run_cancels
			WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2)),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)).Scan(&tombstones); err != nil {
			return fmt.Errorf("store: park run tombstone: %w", err)
		}
		if tombstones > 0 || run.Status == RunStatusCanceling || run.Status == RunStatusCanceled {
			return nil
		}
		if err := e.validateRunTask(ctx, sessionID, run.TaskID); err != nil {
			return fmt.Errorf("store: park run task card: %w", err)
		}
		parkable := false
		switch run.Status {
		case RunStatusPending:
			parkable = true
		case RunStatusRunning:
			active, hasActive, err := e.latestActiveAttempt(ctx, run.RunID)
			if err != nil {
				return err
			}
			if !hasActive || active.LeaseUntil == nil || !active.LeaseUntil.After(e.now()) {
				parkable = true
			}
		}
		if !parkable {
			return nil
		}
		now := e.now()
		uq := fmt.Sprintf(`UPDATE runs SET status = 'failed', queue_reason = NULL,
			queue_block_reason = NULL, last_error = %s, updated_at = %s
			WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		tag, err := e.tx.Exec(ctx, uq, reason, e.d.timeArg(now),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID))
		if err != nil {
			return fmt.Errorf("store: park run: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		parked = true
		if run.Status == RunStatusRunning {
			ua := fmt.Sprintf(`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
				lease_until = NULL, ended_at = %s
				WHERE tenant_id = %s AND run_id = %s AND status IN ('running', 'canceling')`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if _, err := e.tx.Exec(ctx, ua, e.d.timeArg(now), e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
				return fmt.Errorf("store: park abandon attempt: %w", err)
			}
		}
		// A parked head is terminal for the session's head rule; promote the
		// next queued Run or clear the pointer (GetRun falls back to last_run_id).
		if err := e.promoteHeadLocked(ctx, &state, "park_terminal"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return parked, nil
}

// ResumeAttemptCount counts every committed resume.attempt fact of a session.
// It mints the supervisor's idempotency ordinal; the kernel's dedupe index
// makes a concurrent scan with the same ordinal a no-op.
func (s *Store) ResumeAttemptCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {

	return s.sqlite.resumeAttemptCount(ctx, tenantID, sessionID)

}

// AutoResumeCount counts the supervisor automatic resumes charged to the retry
// budget. Operator resumes are deliberately excluded: an explicit operator
// decision restarts the budget rather than consuming it.
func (s *Store) AutoResumeCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {

	return s.sqlite.autoResumeCount(ctx, tenantID, sessionID)

}

// LastAutoResume returns the newest counted automatic resume time.
func (s *Store) LastAutoResume(ctx context.Context, tenantID, sessionID uuid.UUID) (time.Time, bool, error) {

	return s.sqlite.lastAutoResume(ctx, tenantID, sessionID)

}

// EscalationCount counts committed supervision.escalated facts.
func (s *Store) EscalationCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {

	return s.sqlite.escalationCount(ctx, tenantID, sessionID)

}

// EscalationsSince counts escalations at or after one failure epoch's start.
func (s *Store) EscalationsSince(ctx context.Context, tenantID, sessionID uuid.UUID, since time.Time) (int, error) {

	return s.sqlite.escalationsSince(ctx, tenantID, sessionID, since)

}

// LatestSelection returns the newest selection fact (the model identity a run
// resolves) or nil. It backs the providerFallback decision without replaying a
// long log.
func (s *Store) LatestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error) {

	return s.sqlite.latestSelection(ctx, tenantID, sessionID)

}
