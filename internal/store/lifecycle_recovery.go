package store

// Canceling-Run recovery (change: keel-durable-run-lifecycle, design 4.4/5.2).
//
// A stop leaves a Run canceling while a live attempt settles through Finish.
// If the process dies instead, no Finish arrives and the head would stay
// canceling forever (the claim predicate excludes canceling Runs). This sweep
// terminalizes only canceling Runs that no longer have a live active attempt.
// It is the same attempt state machine as BeginStop: an expired active attempt
// becomes abandoned, historical terminal attempts are preserved, and a
// historical abandoned/absent attempt yields `recovered`.
//
// The sweep is deliberately a store primitive, not a background scheduler: the
// supervisor/worker wiring for periodic recovery is a later task. It is
// idempotent (only status='canceling' rows are candidates) and writes one
// run.canceled per Run under the run lock.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// RecoverCancelingRuns terminalizes up to limit canceling Runs of one tenant
// and returns the targets it changed. A Run with a live active attempt is left
// for its worker to finish; a Run that no longer exists is skipped.
func (s *Store) RecoverCancelingRuns(ctx context.Context, tenantID uuid.UUID, limit int) ([]StopTarget, error) {
	if limit <= 0 {
		limit = 200
	}
	if tenantID == uuid.Nil {
		return nil, ErrNoTenantScope
	}
	var recovered []StopTarget
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		// Build a fresh slice per attempt: the lifecycle transaction may retry
		// after a commit failure, and appending to the outer slice would duplicate
		// targets and trip the limit early.
		out := make([]StopTarget, 0)
		sessionIDs, err := e.cancelingSessionIDs(ctx, limit)
		if err != nil {
			return err
		}
		now := e.now()
		for _, sessionID := range sessionIDs {
			if len(out) >= limit {
				break
			}
			state, err := e.lockSession(ctx, sessionID)
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			runs, err := e.lockCancelingRuns(ctx, sessionID)
			if err != nil {
				return err
			}
			for _, run := range runs {
				if len(out) >= limit {
					break
				}
				target, changed, err := e.recoverCancelingRunLocked(ctx, &state, run, now)
				if err != nil {
					return err
				}
				if changed {
					out = append(out, target)
				}
			}
		}
		recovered = out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return recovered, nil
}

func (e *lcEngine) cancelingSessionIDs(ctx context.Context, limit int) ([]uuid.UUID, error) {
	q := fmt.Sprintf(`SELECT DISTINCT session_id FROM runs
		WHERE tenant_id = %s AND status = 'canceling'
		ORDER BY session_id LIMIT %s`, e.d.p(1), e.d.p(2))
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list canceling sessions: %w", err)
	}
	defer rows.Close()
	out := make([]uuid.UUID, 0)
	for rows.Next() {
		var raw any
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		sessionID, err := uuidFromAny(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, sessionID)
	}
	return out, rows.Err()
}

func (e *lcEngine) lockCancelingRuns(ctx context.Context, sessionID uuid.UUID) ([]RunRecord, error) {
	q := fmt.Sprintf(`SELECT `+lcRunColumns+` FROM runs
		WHERE tenant_id = %s AND session_id = %s AND status = 'canceling'
		ORDER BY run_id`, e.d.p(1), e.d.p(2))
	if !e.d.sqlite {
		q += " FOR UPDATE"
	}
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	if err != nil {
		return nil, fmt.Errorf("store: lock canceling runs: %w", err)
	}
	defer rows.Close()
	out := make([]RunRecord, 0)
	for rows.Next() {
		run, err := e.scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// recoveryOutcome applies the ordered decision table's recovery rows. The
// spawn-timeout row is checked first even though a queued spawn placeholder is
// normally handled by CancelSpawnTimeout; a corrupted canceling spawn row must
// still not be reported as `recovered`.
func recoveryOutcome(run RunRecord, attemptStatus string, hasAttempt bool) string {
	if run.QueueReason == QueueReasonSpawn && run.StartSeq == 0 {
		return CancelOutcomeSpawnTimeout
	}
	if hasAttempt {
		switch attemptStatus {
		case AttemptStatusSettled, AttemptStatusFailed, AttemptStatusCanceled:
			return CancelOutcomeAttemptTerminal
		}
	}
	return CancelOutcomeRecovered
}

func (e *lcEngine) recoverCancelingRunLocked(ctx context.Context, state *SessionRunState, run RunRecord, now time.Time) (StopTarget, bool, error) {
	if run.Status != RunStatusCanceling {
		return StopTarget{}, false, nil
	}
	var (
		attemptID     *uuid.UUID
		attemptStatus string
		hasAttempt    bool
	)
	active, found, err := e.lockStopActiveAttempt(ctx, run.RunID, now)
	if err != nil {
		return StopTarget{}, false, err
	}
	if found {
		if active.Live {
			// A live attempt owns its settlement through Finish.
			return StopTarget{}, false, nil
		}
		aid := active.AttemptID
		attemptID, attemptStatus, hasAttempt = &aid, AttemptStatusAbandoned, true
		// The only allowed attempt rewrite: the live-status attempt whose lease
		// already expired becomes abandoned. The event outcome is computed from
		// the locked pre-mutation snapshot below (recovered, unless a spawn row
		// matches the timeout row).
		ua := fmt.Sprintf(`UPDATE run_attempts SET status = 'abandoned',
			outcome = 'abandoned', lease_until = NULL, ended_at = %s
			WHERE tenant_id = %s AND attempt_id = %s AND status IN ('running', 'canceling')`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		tag, err := e.tx.Exec(ctx, ua, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(active.AttemptID))
		if err != nil {
			return StopTarget{}, false, fmt.Errorf("store: abandon recovered attempt: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return StopTarget{}, false, fmt.Errorf("store: recovered attempt %s changed under lock", active.AttemptID)
		}
		// Pre-mutation attempt status for the decision table.
		attemptStatus = AttemptStatusRunning
	} else if hist, ok, err := e.latestHistoricalAttempt(ctx, run.RunID); err != nil {
		return StopTarget{}, false, err
	} else if ok {
		aid := hist.AttemptID
		attemptID, attemptStatus, hasAttempt = &aid, hist.Status, true
	}
	outcome := recoveryOutcome(run, attemptStatus, hasAttempt)
	updated, err := e.updateRunStatusOnStop(ctx, run.RunID, RunStatusCanceled, RunStatusCanceling)
	if err != nil {
		return StopTarget{}, false, err
	}
	if updated != RunStatusCanceled {
		return StopTarget{}, false, fmt.Errorf("store: recovery left run %s in %q", run.RunID, updated)
	}
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
		WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
	if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return StopTarget{}, false, fmt.Errorf("store: cancel recovered queue row: %w", err)
	}
	payloadMap := map[string]any{
		"runId":        run.RunID.String(),
		"taskId":       run.TaskID.String(),
		"status":       "canceled",
		"statusBefore": RunStatusCanceling,
		"statusAfter":  RunStatusCanceled,
		"outcome":      outcome,
	}
	if attemptID != nil {
		payloadMap["attemptId"] = attemptID.String()
	}
	payload, err := jsonPayload(payloadMap)
	if err != nil {
		return StopTarget{}, false, err
	}
	if _, err := e.insertEventLocked(ctx, run.SessionID, "run.canceled", payload,
		"run-canceled:"+run.RunID.String(), now); err != nil {
		return StopTarget{}, false, err
	}
	if state.HeadRunID != nil && *state.HeadRunID == run.RunID {
		if err := e.promoteHeadLocked(ctx, state, "recovery_canceled"); err != nil {
			return StopTarget{}, false, err
		}
	}
	return StopTarget{
		RunID: run.RunID, SessionID: run.SessionID, AttemptID: attemptID, TaskID: run.TaskID,
		StatusBefore: RunStatusCanceling, StatusAfter: RunStatusCanceled,
		Status: RunStatusCanceled, Terminal: true,
	}, true, nil
}

// RecoverSpawnTimeouts terminalizes unstarted spawn placeholders whose
// updated_at is older than before. It is the recovery sweep's row 1
// (`spawn_timeout`), kept separate from canceling recovery because the
// placeholder is queued, not canceling. The normal per-session timeout path is
// CancelSpawnTimeout; this bounded sweep lets a restart clean up abandoned
// children without guessing their age from a process clock.
func (s *Store) RecoverSpawnTimeouts(ctx context.Context, tenantID uuid.UUID, before time.Time, limit int) ([]StopTarget, error) {
	if limit <= 0 {
		limit = 200
	}
	if tenantID == uuid.Nil {
		return nil, ErrNoTenantScope
	}
	var recovered []StopTarget
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		out := make([]StopTarget, 0)
		// The placeholder Run's creation is the timeout clock, not
		// sessions.updated_at (an unrelated session touch must not postpone it).
		// The COALESCE fallback is only for a corrupt pending spawn with no
		// head; that branch below is cleanup (spawn_state canceled, pointer
		// cleared) and emits no run.canceled because there is no Run to
		// terminalize. It is not a second timeout clock for healthy rows.
		q := fmt.Sprintf(`SELECT s.session_id FROM sessions s
			LEFT JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
			WHERE s.tenant_id = %s AND s.spawn_state = 'pending'
			  AND COALESCE(r.created_at, s.updated_at) < %s
			ORDER BY s.session_id LIMIT %s`, e.d.p(1), e.d.p(2), e.d.p(3))
		rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.timeArg(before), limit)
		if err != nil {
			return fmt.Errorf("store: list spawn timeouts: %w", err)
		}
		var sessionIDs []uuid.UUID
		for rows.Next() {
			var raw any
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return err
			}
			sessionID, err := uuidFromAny(raw)
			if err != nil {
				rows.Close()
				return err
			}
			sessionIDs = append(sessionIDs, sessionID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, sessionID := range sessionIDs {
			if len(out) >= limit {
				break
			}
			state, err := e.lockSession(ctx, sessionID)
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if state.SpawnState != SpawnStatePending {
				continue
			}
			if state.HeadRunID == nil {
				if err := e.setSpawnState(ctx, sessionID, SpawnStateCanceled); err != nil {
					return err
				}
				continue
			}
			run, err := e.getRun(ctx, *state.HeadRunID, true)
			if err != nil {
				if errors.Is(err, ErrRunNotFound) {
					if err := e.clearSpawnHeadLocked(ctx, sessionID); err != nil {
						return err
					}
					continue
				}
				return err
			}
			if !isSpawnPlaceholder(run) {
				if err := e.clearSpawnHeadLocked(ctx, sessionID); err != nil {
					return err
				}
				continue
			}
			if err := e.terminalizePlaceholderLocked(ctx, sessionID, run.RunID, CancelOutcomeSpawnTimeout, "spawn placeholder timed out"); err != nil {
				return err
			}
			out = append(out, StopTarget{
				RunID: run.RunID, SessionID: sessionID, TaskID: run.TaskID,
				StatusBefore: RunStatusQueued, StatusAfter: RunStatusCanceled,
				Status: RunStatusCanceled, Terminal: true,
			})
		}
		recovered = out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return recovered, nil
}

// clearSpawnHeadLocked cancels a corrupt pending spawn state whose head is
// missing or no longer a spawn placeholder, and drops the dangling pointer.
func (e *lcEngine) clearSpawnHeadLocked(ctx context.Context, sessionID uuid.UUID) error {
	q := fmt.Sprintf(`UPDATE sessions SET spawn_state = 'canceled', head_run_id = NULL,
		updated_at = %s WHERE tenant_id = %s AND session_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	_, err := e.tx.Exec(ctx, q, e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	return err
}
