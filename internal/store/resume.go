package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// RequeueOutcome is the durable run state after an explicit resume request.
type RequeueOutcome struct {
	// Status is "requeued", "pending", "running", "done" or "no_run".
	Status   string
	Attempts int
}

// RequeueRun re-enqueues an existing session's run for an explicit resume. It
// never creates a session, an input or a card: the run row is the same row, and
// the ledger the next attempt rebuilds from is the same ledger.
//
// The update runs under the session then run row lock, so a resume that races a
// live attempt observes "running" and does not duplicate it. A terminal (done)
// run is reported as "done", never silently reopened: resume continues an
// interrupted task, it does not restart a completed one. A failed run's attempt
// budget is reset because an explicit resume is a new operator decision; the
// historical attempts stay in the ledger, only the retry budget restarts.
//
// An expired active attempt is terminalized abandoned in the same transaction so
// the Run can be claimed again without violating the one-active-attempt
// constraint.
func (s *Store) RequeueRun(ctx context.Context, tenantID, sessionID uuid.UUID) (RequeueOutcome, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return RequeueOutcome{}, errors.New("store: requeue needs tenant and session")
	}
	var outcome RequeueOutcome
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			outcome = RequeueOutcome{Status: "no_run"}
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: requeue read: %w", err)
		}
		runID := state.HeadRunID
		if runID == nil {
			runID = state.LastRunID
		}
		if runID == nil {
			outcome = RequeueOutcome{Status: "no_run"}
			return nil
		}
		run, err := e.getRun(ctx, *runID, true)
		if errors.Is(err, ErrRunNotFound) {
			outcome = RequeueOutcome{Status: "no_run"}
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: requeue read: %w", err)
		}
		var tombstones int64
		if err := e.tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM run_cancels
			WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2)),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)).Scan(&tombstones); err != nil {
			return fmt.Errorf("store: requeue tombstone: %w", err)
		}
		if tombstones > 0 || run.Status == RunStatusCanceling || run.Status == RunStatusCanceled {
			outcome = RequeueOutcome{Status: "canceled", Attempts: run.AttemptCount}
			return nil
		}
		if err := e.validateRunTask(ctx, sessionID, run.TaskID); err != nil {
			return fmt.Errorf("store: requeue task card: %w", err)
		}
		active, hasActive, err := e.latestActiveAttempt(ctx, run.RunID)
		if err != nil {
			return err
		}
		switch run.Status {
		case RunStatusRunning:
			if hasActive && active.LeaseUntil != nil && active.LeaseUntil.After(e.now()) {
				outcome = RequeueOutcome{Status: "running", Attempts: run.AttemptCount}
				return nil
			}
			// A running row whose lease expired is a crashed attempt: requeue it.
		case RunStatusPending:
			outcome = RequeueOutcome{Status: "pending", Attempts: run.AttemptCount}
			return nil
		case RunStatusQueued:
			// A placement/session-queued run is already waiting for a slot; a
			// resume must not bypass the queue by making it pending. "pending" is
			// the resume vocabulary's "already enqueued, nothing to do".
			outcome = RequeueOutcome{Status: "pending", Attempts: run.AttemptCount}
			return nil
		case RunStatusDone:
			outcome = RequeueOutcome{Status: "done", Attempts: run.AttemptCount}
			return nil
		case RunStatusFailed:
			// Resumable.
		default:
			return fmt.Errorf("store: requeue unknown run status %q", run.Status)
		}
		now := e.now()
		if hasActive {
			ua := fmt.Sprintf(`UPDATE run_attempts SET status = 'abandoned', outcome = 'recovered',
				lease_until = NULL, ended_at = %s
				WHERE tenant_id = %s AND run_id = %s AND status IN ('running', 'canceling')`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if _, err := e.tx.Exec(ctx, ua, e.d.timeArg(now), e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
				return fmt.Errorf("store: requeue abandon attempt: %w", err)
			}
		}
		uq := fmt.Sprintf(`UPDATE runs SET status = 'pending', attempt_count = 0,
			pending_input = %s, queue_reason = NULL, queue_block_reason = NULL,
			last_error = NULL, updated_at = %s
			WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		if _, err := e.tx.Exec(ctx, uq, e.d.boolArg(true), e.d.timeArg(now),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return fmt.Errorf("store: requeue update: %w", err)
		}
		if state.HeadRunID == nil {
			if err := e.setSessionHead(ctx, sessionID, &run.RunID); err != nil {
				return fmt.Errorf("store: requeue restore head: %w", err)
			}
		}
		outcome = RequeueOutcome{Status: "requeued", Attempts: 0}
		return nil
	})
	if err != nil {
		return RequeueOutcome{}, err
	}
	return outcome, nil
}
