package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// FailRunAdmission terminalizes a pending Run whose claim admission closed it
// as unschedulable (legacy/unknown memory estimate). In one transaction it sets
// the Run failed, applies head promotion/clear, cancels an existing session queue
// row, and writes exactly one attemptless run.admission_failed event keyed
// run-admission-failed:<run_id>. It MUST NOT write run.finished (Finish is its
// only writer) and inserts no Attempt.
func (s *Store) FailRunAdmission(ctx context.Context, tenantID, runID uuid.UUID, reason string) (RunRecord, error) {
	var out RunRecord
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		// Resolve the session first, then lock session -> run (fixed lock order).
		var rawSession any
		q := fmt.Sprintf(`SELECT session_id FROM runs WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2))
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&rawSession); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrRunNotFound
			}
			return err
		}
		sessionID, err := uuidFromAny(rawSession)
		if err != nil {
			return err
		}
		state, err := e.lockSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrRunNotFound
			}
			return err
		}
		run, err := e.getRun(ctx, runID, true)
		if err != nil {
			return err
		}
		if TerminalRunStatus(run.Status) {
			// Idempotent replay of an already-closed admission failure: only the
			// first call wrote the event; return the current row.
			out = run
			return nil
		}
		if run.Status != RunStatusPending {
			return fmt.Errorf("store: admission failure requires a pending run, got %q", run.Status)
		}
		now := e.now()
		if err := e.failAdmissionLocked(ctx, &state, run, reason, now); err != nil {
			return err
		}
		out = run
		out.Status = RunStatusFailed
		out.LastError = reason
		out.UpdatedAt = now
		return nil
	})
	return out, err
}

// failAdmissionLocked terminalizes a pending head Run as admission-failed
// inside a transaction that already holds the session and Run locks. It is the
// shared core of FailRunAdmission and claim-time admission (unknown memory
// estimate): failed status, no attempt, one attemptless run.admission_failed
// event, queue-row cancellation, and head promotion/clear.
func (e *lcEngine) failAdmissionLocked(ctx context.Context, state *SessionRunState, run RunRecord, reason string, now time.Time) error {
	if TerminalRunStatus(run.Status) {
		return nil
	}
	if run.Status != RunStatusPending {
		return fmt.Errorf("store: admission failure requires a pending run, got %q", run.Status)
	}
	ur := fmt.Sprintf(`UPDATE runs SET status = 'failed', queue_reason = NULL,
		queue_block_reason = NULL, last_error = COALESCE(NULLIF(%s, ''), last_error),
		updated_at = %s WHERE tenant_id = %s AND run_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	if _, err := e.tx.Exec(ctx, ur, reason, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return fmt.Errorf("store: fail admission run: %w", err)
	}
	// A direct pending head has no queue row (no-op); a queued successor has
	// its own row and is promoted below, not canceled.
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
		WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
	if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return fmt.Errorf("store: cancel admission queue row: %w", err)
	}
	payload, err := jsonPayload(map[string]any{
		"runId":   run.RunID.String(),
		"taskId":  run.TaskID.String(),
		"status":  "failed",
		"outcome": "admission_unschedulable",
		"reason":  reason,
	})
	if err != nil {
		return err
	}
	if _, err := e.insertEventLocked(ctx, state.SessionID, "run.admission_failed", payload,
		"run-admission-failed:"+run.RunID.String(), now); err != nil {
		return err
	}
	if state.HeadRunID != nil && *state.HeadRunID == run.RunID {
		return e.promoteHeadLocked(ctx, state, "admission_failed")
	}
	return nil
}
