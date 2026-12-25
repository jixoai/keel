package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// normalizeStopScope validates the scope shape and fills defaults for the
// route resource id.
func normalizeStopScope(tenantID uuid.UUID, scope StopScope) (StopScope, error) {
	switch scope.Kind {
	case StopScopeRun, StopScopeRootRun:
		if scope.RunID == nil && scope.ResourceID != uuid.Nil {
			id := scope.ResourceID
			scope.RunID = &id
		}
		if scope.RunID == nil || *scope.RunID == uuid.Nil || scope.SessionID != nil {
			return StopScope{}, ErrInvalidStopScope
		}
		if scope.ResourceID == uuid.Nil {
			scope.ResourceID = *scope.RunID
		}
		if scope.ResourceID != *scope.RunID {
			return StopScope{}, ErrStopRouteMismatch
		}
	case StopScopeSession, StopScopeSessionSubtree:
		if scope.SessionID == nil && scope.ResourceID != uuid.Nil {
			id := scope.ResourceID
			scope.SessionID = &id
		}
		if scope.SessionID == nil || *scope.SessionID == uuid.Nil || scope.RunID != nil {
			return StopScope{}, ErrInvalidStopScope
		}
		if scope.ResourceID == uuid.Nil {
			scope.ResourceID = *scope.SessionID
		}
		if scope.ResourceID != *scope.SessionID {
			return StopScope{}, ErrStopRouteMismatch
		}
	case StopScopeTenant:
		if scope.RunID != nil || scope.SessionID != nil {
			return StopScope{}, ErrInvalidStopScope
		}
		if scope.ResourceID == uuid.Nil {
			scope.ResourceID = tenantID
		}
		if scope.ResourceID != tenantID {
			return StopScope{}, ErrStopRouteMismatch
		}
	default:
		return StopScope{}, ErrInvalidStopScope
	}
	return scope, nil
}

// BeginStop runs one idempotent stop batch transaction. It requires a durable
// request_id; a replay of the same id+scope returns the original stop_id/epoch
// and target identities with current statuses re-read, without incrementing
// the epoch. A conflicting scope is ErrStopRequestConflict.
func (s *Store) BeginStop(ctx context.Context, req BeginStopRequest) (StopResult, error) {
	req.RequestID = strings.TrimSpace(req.RequestID)
	if req.RequestID == "" {
		return StopResult{}, ErrStopRequestIDRequired
	}
	if req.TenantID == uuid.Nil {
		return StopResult{}, ErrNoTenantScope
	}
	scope, err := normalizeStopScope(req.TenantID, req.Scope)
	if err != nil {
		return StopResult{}, err
	}
	req.Scope = scope
	var out StopResult
	err = s.runLifecycleTx(ctx, req.TenantID, func(e *lcEngine) error {
		res, err := e.beginStop(ctx, req)
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

func (e *lcEngine) beginStop(ctx context.Context, req BeginStopRequest) (StopResult, error) {
	scopeHash := stopScopeHash(e.tenantID, req.Scope)
	// An existing batch wins before scope-existence validation: replaying a
	// valid request id with a different scope is a typed 409 conflict even if
	// the new scope names a pruned/missing resource.
	if existing, ok, err := e.findStopBatchByRequest(ctx, req.RequestID); err != nil {
		return StopResult{}, err
	} else if ok {
		if existing.ScopeHash != scopeHash {
			return StopResult{}, ErrStopRequestConflict
		}
		return e.stopResultForBatch(ctx, existing)
	}
	// The epoch is the first row lock of a stop. The stop_batches insert below
	// takes FK KEY SHARE locks on scope_run_id/scope_session_id; taking it first
	// keeps retention (shared epoch -> session/Run locks) and BeginStop
	// (exclusive epoch -> session/Run locks) in one global lock order.
	if _, err := e.lockEpochExclusive(ctx); err != nil {
		return StopResult{}, err
	}
	// Another BeginStop with the same request id may have committed while this
	// transaction waited for the epoch. Replay it without allocating an epoch.
	if existing, ok, err := e.findStopBatchByRequest(ctx, req.RequestID); err != nil {
		return StopResult{}, err
	} else if ok {
		if existing.ScopeHash != scopeHash {
			return StopResult{}, ErrStopRequestConflict
		}
		return e.stopResultForBatch(ctx, existing)
	}
	// Validate the scope resource exists while holding the exclusive epoch: a
	// concurrent retention sweep needs the shared epoch to delete an old Run, so
	// it cannot remove the scope between this check and the stop_batches insert.
	if err := e.validateStopScopeResource(ctx, req.Scope); err != nil {
		return StopResult{}, err
	}
	stopID := uuid.New()
	now := e.now()
	insert := fmt.Sprintf(`INSERT INTO stop_batches (tenant_id, stop_id, request_id,
		scope_hash, scope_kind, scope_run_id, scope_session_id, epoch, reason, created_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s,NULL,%s,%s)
		ON CONFLICT (tenant_id, request_id) DO NOTHING`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7),
		e.d.p(8), e.d.p(9))
	tag, err := e.tx.Exec(ctx, insert, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID),
		req.RequestID, scopeHash, req.Scope.Kind,
		e.d.uuidPtrArg(req.Scope.RunID), e.d.uuidPtrArg(req.Scope.SessionID),
		req.Reason, e.d.timeArg(now))
	if err != nil {
		return StopResult{}, fmt.Errorf("store: insert stop batch: %w", err)
	}
	if tag.RowsAffected() == 0 {
		existing, ok, err := e.findStopBatchByRequest(ctx, req.RequestID)
		if err != nil {
			return StopResult{}, err
		}
		if !ok {
			return StopResult{}, fmt.Errorf("store: stop batch conflict vanished for request %q", req.RequestID)
		}
		if existing.ScopeHash != scopeHash {
			return StopResult{}, ErrStopRequestConflict
		}
		return e.stopResultForBatch(ctx, existing)
	}

	// Allocate the stop epoch and hold its exclusive row lock to commit. The
	// epoch row is already exclusively locked above.
	epoch, err := e.incrementEpochExclusive(ctx)
	if err != nil {
		return StopResult{}, err
	}
	ub := fmt.Sprintf(`UPDATE stop_batches SET epoch = %s WHERE tenant_id = %s AND stop_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, ub, epoch, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID)); err != nil {
		return StopResult{}, fmt.Errorf("store: record stop epoch: %w", err)
	}

	// Resolve and lock the target session set in ascending session key order.
	sessionIDs, err := e.stopTargetSessions(ctx, req.Scope, epoch)
	if err != nil {
		return StopResult{}, err
	}
	lockedStates := make(map[uuid.UUID]SessionRunState, len(sessionIDs))
	for _, sid := range sessionIDs {
		state, err := e.lockSession(ctx, sid)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
			if req.Scope.Kind == StopScopeSession || req.Scope.Kind == StopScopeSessionSubtree {
				if req.Scope.SessionID != nil && *req.Scope.SessionID == sid {
					return StopResult{}, ErrStopScopeNotFound
				}
			}
			continue
		}
		if err != nil {
			return StopResult{}, err
		}
		lockedStates[sid] = state
	}

	candidates, err := e.lockStopCandidates(ctx, req.Scope, sessionIDs, epoch)
	if err != nil {
		return StopResult{}, err
	}
	// Process targets in ascending run_id order (already ordered by the lock
	// query); every locked candidate is a target, including no-op canceling.
	targets := make([]StopTarget, 0, len(candidates))
	headTerminated := make(map[uuid.UUID]bool)
	scopeID := req.Scope.ResourceID.String()
	for i := range candidates {
		cand := candidates[i]
		res, err := e.applyStopTarget(ctx, stopID, epoch, req, scopeID, cand, now)
		if err != nil {
			return StopResult{}, err
		}
		targets = append(targets, res.Target)
		if res.HeadTerminated {
			headTerminated[cand.SessionID] = true
		}
	}
	// Apply the head promotion/clear rule after every target's queue row has
	// been updated in this transaction.
	for sid := range headTerminated {
		state := lockedStates[sid]
		if err := e.promoteHeadLocked(ctx, &state, "stop_terminal"); err != nil {
			return StopResult{}, err
		}
		lockedStates[sid] = state
	}
	scopeSessions, err := e.stopScopeSessions(ctx, req.Scope, sessionIDs, epoch)
	if err != nil {
		return StopResult{}, err
	}
	return StopResult{StopID: stopID, Epoch: epoch, Targets: targets, ScopeSessions: scopeSessions, Replayed: false}, nil
}

type stopTargetApplyResult struct {
	Target         StopTarget
	HeadTerminated bool
}

// updateRunStatusOnStop applies one conditional status mutation and returns the
// status carried by the affected row. The candidate Run is already locked, so a
// zero-row update means the locked snapshot and the row diverged; fail closed
// instead of silently dropping a target. A `canceling` candidate intentionally
// writes the same value: the no-op UPDATE ... RETURNING still proves the target
// entered the affected row set.
func (e *lcEngine) updateRunStatusOnStop(ctx context.Context, runID uuid.UUID, status string, allowed ...string) (string, error) {
	if len(allowed) == 0 {
		return "", ErrInvalidStopScope
	}
	quoted := make([]string, 0, len(allowed))
	for _, candidate := range allowed {
		quoted = append(quoted, "'"+candidate+"'")
	}
	// The operator's reason lives in run_cancels and the stop event, never in
	// runs.last_error: a canceled Run is not an errored Run.
	q := fmt.Sprintf(`UPDATE runs SET status = %s, queue_reason = NULL,
		queue_block_reason = NULL, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s AND status IN (%s)
		RETURNING status`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), strings.Join(quoted, ","))
	var updated string
	if err := e.tx.QueryRow(ctx, q, status, e.d.timeArg(e.now()),
		e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&updated); err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("store: stop target %s changed under lock", runID)
		}
		return "", fmt.Errorf("store: update stop target %s: %w", runID, err)
	}
	return updated, nil
}

func (e *lcEngine) applyStopTarget(ctx context.Context, stopID uuid.UUID, epoch int64, req BeginStopRequest, scopeID string, cand RunRecord, now time.Time) (stopTargetApplyResult, error) {
	before := cand.Status
	statusAfter := before
	attemptID := (*uuid.UUID)(nil)
	outcome := ""
	live := false

	switch before {
	case RunStatusQueued, RunStatusPending:
		// Conditional UPDATE ... RETURNING: the locked candidate is the target,
		// and this statement proves it still carries the status the lock saw.
		// queued/pending targets never select a historical attempt; the queue
		// fields leave with the status in one mutation.
		updated, err := e.updateRunStatusOnStop(ctx, cand.RunID, RunStatusCanceled,
			RunStatusQueued, RunStatusPending)
		if err != nil {
			return stopTargetApplyResult{}, err
		}
		statusAfter = updated
		outcome = CancelOutcomeQueuedCanceled
	case RunStatusRunning, RunStatusCanceling:
		active, found, err := e.lockStopActiveAttempt(ctx, cand.RunID, now)
		if err != nil {
			return stopTargetApplyResult{}, err
		}
		if found {
			aid := active.AttemptID
			attemptID = &aid
			if active.Live {
				live = true
				ua := fmt.Sprintf(`UPDATE run_attempts SET status = 'canceling'
					WHERE tenant_id = %s AND attempt_id = %s AND status IN ('running', 'canceling')`,
					e.d.p(1), e.d.p(2))
				tag, err := e.tx.Exec(ctx, ua, e.d.uuidArg(e.tenantID), e.d.uuidArg(active.AttemptID))
				if err != nil {
					return stopTargetApplyResult{}, fmt.Errorf("store: mark attempt canceling: %w", err)
				}
				if tag.RowsAffected() != 1 {
					return stopTargetApplyResult{}, fmt.Errorf("store: stop attempt %s changed under lock", active.AttemptID)
				}
				// The canceling branch intentionally writes the same status so a
				// stop-before-stop target still enters the returned row set.
				updated, err := e.updateRunStatusOnStop(ctx, cand.RunID, RunStatusCanceling,
					RunStatusRunning, RunStatusCanceling)
				if err != nil {
					return stopTargetApplyResult{}, err
				}
				statusAfter = updated
			} else {
				statusAfter = RunStatusCanceled
				outcome = CancelOutcomeAttemptExpired
				ua := fmt.Sprintf(`UPDATE run_attempts SET status = 'abandoned',
					outcome = 'attempt_expired', ended_at = %s
					WHERE tenant_id = %s AND attempt_id = %s AND status IN ('running', 'canceling')`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				tag, err := e.tx.Exec(ctx, ua, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(active.AttemptID))
				if err != nil {
					return stopTargetApplyResult{}, fmt.Errorf("store: abandon expired attempt: %w", err)
				}
				if tag.RowsAffected() != 1 {
					return stopTargetApplyResult{}, fmt.Errorf("store: expired attempt %s changed under lock", active.AttemptID)
				}
				updated, err := e.updateRunStatusOnStop(ctx, cand.RunID, RunStatusCanceled,
					RunStatusRunning, RunStatusCanceling)
				if err != nil {
					return stopTargetApplyResult{}, err
				}
				statusAfter = updated
			}
		} else {
			// No active attempt: snapshot the latest historical attempt without
			// rewriting it; its status chooses the outcome.
			hist, hasHist, err := e.latestHistoricalAttempt(ctx, cand.RunID)
			if err != nil {
				return stopTargetApplyResult{}, err
			}
			if hasHist {
				hid := hist.AttemptID
				attemptID = &hid
				switch hist.Status {
				case AttemptStatusAbandoned:
					outcome = CancelOutcomeAttemptAbandoned
				case AttemptStatusSettled, AttemptStatusFailed, AttemptStatusCanceled:
					outcome = CancelOutcomeAttemptTerminal
				default:
					outcome = CancelOutcomeAttemptMissing
				}
			} else {
				outcome = CancelOutcomeAttemptMissing
			}
			updated, err := e.updateRunStatusOnStop(ctx, cand.RunID, RunStatusCanceled,
				RunStatusRunning, RunStatusCanceling)
			if err != nil {
				return stopTargetApplyResult{}, err
			}
			statusAfter = updated
		}
	default:
		return stopTargetApplyResult{}, fmt.Errorf("store: unexpected stop candidate status %q", before)
	}

	// Queue row cleanup and spawn_state cancellation are part of the same target
	// mutation (direct pending heads have no queue row: the UPDATE is a no-op).
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
		WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
	if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(cand.RunID)); err != nil {
		return stopTargetApplyResult{}, fmt.Errorf("store: cancel session queue row: %w", err)
	}
	if cand.QueueReason == QueueReasonSpawn {
		ss := fmt.Sprintf(`UPDATE sessions SET spawn_state = 'canceled', updated_at = %s
			WHERE tenant_id = %s AND session_id = %s AND spawn_state = 'pending'`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		if _, err := e.tx.Exec(ctx, ss, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(cand.SessionID)); err != nil {
			return stopTargetApplyResult{}, fmt.Errorf("store: mark spawn placeholder canceled: %w", err)
		}
	}

	// Write the target's historical run_cancels row (one per stop/run).
	insc := fmt.Sprintf(`INSERT INTO run_cancels (tenant_id, stop_id, run_id, attempt_id,
		epoch, status_before, status_after, reason, requested_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s)`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7), e.d.p(8), e.d.p(9))
	if _, err := e.tx.Exec(ctx, insc, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID),
		e.d.uuidArg(cand.RunID), e.d.uuidPtrArg(attemptID), epoch, before, statusAfter,
		req.Reason, e.d.timeArg(now)); err != nil {
		return stopTargetApplyResult{}, fmt.Errorf("store: insert run cancel row: %w", err)
	}

	// Events: a still-live cancel target writes run.cancel_requested; any target
	// terminalized canceled in this batch writes run.canceled exactly once.
	if statusAfter == RunStatusCanceling && live && attemptID != nil {
		payload, err := jsonPayload(map[string]any{
			"stopId":       stopID.String(),
			"epoch":        epoch,
			"scopeKind":    req.Scope.Kind,
			"scopeId":      scopeID,
			"runId":        cand.RunID.String(),
			"attemptId":    attemptID.String(),
			"taskId":       cand.TaskID.String(),
			"statusBefore": before,
			"statusAfter":  statusAfter,
			"reason":       req.Reason,
		})
		if err != nil {
			return stopTargetApplyResult{}, err
		}
		if _, err := e.insertEventLocked(ctx, cand.SessionID, "run.cancel_requested", payload,
			"stop-run:"+stopID.String()+":"+cand.RunID.String(), now); err != nil {
			return stopTargetApplyResult{}, err
		}
	} else if statusAfter == RunStatusCanceled {
		payloadMap := map[string]any{
			"stopId":       stopID.String(),
			"epoch":        epoch,
			"scopeKind":    req.Scope.Kind,
			"scopeId":      scopeID,
			"runId":        cand.RunID.String(),
			"taskId":       cand.TaskID.String(),
			"status":       "canceled",
			"statusBefore": before,
			"statusAfter":  "canceled",
			"outcome":      outcome,
		}
		if attemptID != nil {
			payloadMap["attemptId"] = attemptID.String()
		}
		if req.Reason != "" {
			payloadMap["reason"] = req.Reason
		}
		payload, err := jsonPayload(payloadMap)
		if err != nil {
			return stopTargetApplyResult{}, err
		}
		if _, err := e.insertEventLocked(ctx, cand.SessionID, "run.canceled", payload,
			"run-canceled:"+cand.RunID.String(), now); err != nil {
			return stopTargetApplyResult{}, err
		}
	}

	headTerminated := false
	if statusAfter == RunStatusCanceled {
		state, err := e.sessionStateForStop(ctx, cand.SessionID)
		if err != nil {
			return stopTargetApplyResult{}, err
		}
		if state.HeadRunID != nil && *state.HeadRunID == cand.RunID {
			headTerminated = true
		}
	}
	return stopTargetApplyResult{
		Target: StopTarget{
			RunID: cand.RunID, SessionID: cand.SessionID, AttemptID: attemptID, TaskID: cand.TaskID,
			StatusBefore: before, StatusAfter: statusAfter, Status: statusAfter,
			Terminal: TerminalRunStatus(statusAfter),
		},
		HeadTerminated: headTerminated,
	}, nil
}

// sessionStateForStop reads the current head pointer inside the locked
// transaction; the caller already locked the session row in beginStop.
func (e *lcEngine) sessionStateForStop(ctx context.Context, sessionID uuid.UUID) (SessionRunState, error) {
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		return SessionRunState{}, fmt.Errorf("store: read stop target session: %w", err)
	}
	return state, nil
}

type activeAttemptStop struct {
	AttemptID uuid.UUID
	Live      bool
}

func (e *lcEngine) lockStopActiveAttempt(ctx context.Context, runID uuid.UUID, now time.Time) (activeAttemptStop, bool, error) {
	liveExpr := "CASE WHEN lease_until IS NOT NULL AND lease_until > " + e.d.p(3) + " THEN 1 ELSE 0 END"
	if !e.d.sqlite {
		liveExpr = "CASE WHEN lease_until IS NOT NULL AND lease_until > " + e.d.p(3) + " THEN 1 ELSE 0 END"
	}
	q := fmt.Sprintf(`SELECT attempt_id, `+liveExpr+` FROM run_attempts
		WHERE tenant_id = %s AND run_id = %s AND status IN ('running', 'canceling')
		ORDER BY lease_epoch DESC, attempt_id DESC LIMIT 1`, e.d.p(1), e.d.p(2))
	if !e.d.sqlite {
		q += " FOR UPDATE"
	}
	var rawID any
	var live int64
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID), e.d.timeArg(now)).Scan(&rawID, &live)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return activeAttemptStop{}, false, nil
	}
	if err != nil {
		return activeAttemptStop{}, false, fmt.Errorf("store: lock active attempt: %w", err)
	}
	aid, err := uuidFromAny(rawID)
	if err != nil {
		return activeAttemptStop{}, false, err
	}
	return activeAttemptStop{AttemptID: aid, Live: live != 0}, true, nil
}

type historicalAttempt struct {
	AttemptID uuid.UUID
	Status    string
}

func (e *lcEngine) latestHistoricalAttempt(ctx context.Context, runID uuid.UUID) (historicalAttempt, bool, error) {
	q := fmt.Sprintf(`SELECT attempt_id, status FROM run_attempts
		WHERE tenant_id = %s AND run_id = %s
		ORDER BY lease_epoch DESC, attempt_id DESC LIMIT 1`, e.d.p(1), e.d.p(2))
	var rawID any
	var status string
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&rawID, &status)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return historicalAttempt{}, false, nil
	}
	if err != nil {
		return historicalAttempt{}, false, fmt.Errorf("store: latest historical attempt: %w", err)
	}
	aid, err := uuidFromAny(rawID)
	if err != nil {
		return historicalAttempt{}, false, err
	}
	return historicalAttempt{AttemptID: aid, Status: status}, true, nil
}

// validateStopScopeResource enforces the existence checks (missing scope ->
// typed 404; root_run route requires the named run to be its own root) while
// the caller holds the exclusive stop epoch lock, before inserting the
// stop_batches row. Retention cannot delete an old scope Run without the shared
// epoch lock, so the scope cannot vanish between this check and the insert.
func (e *lcEngine) validateStopScopeResource(ctx context.Context, scope StopScope) error {
	switch scope.Kind {
	case StopScopeRun:
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM runs WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2))
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*scope.RunID)).Scan(&one); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrStopScopeNotFound
			}
			return err
		}
	case StopScopeRootRun:
		run, err := e.getRun(ctx, *scope.RunID, false)
		if err != nil {
			if errors.Is(err, ErrRunNotFound) {
				return ErrStopScopeNotFound
			}
			return err
		}
		if run.RootRunID != run.RunID {
			return ErrStopRouteMismatch
		}
	case StopScopeSession, StopScopeSessionSubtree:
		var owner string
		q := fmt.Sprintf(`SELECT COALESCE(state_owner, 'keel') FROM sessions
			WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2))
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*scope.SessionID)).Scan(&owner); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrStopScopeNotFound
			}
			return err
		}
		// External sessions have no native Runs. A stop must keep the old
		// explicit refusal instead of returning a false 200 with no targets.
		if owner == StateOwnerExternal {
			return ErrExternalSession
		}
	case StopScopeTenant:
		return nil
	default:
		return ErrInvalidStopScope
	}
	return nil
}

func (e *lcEngine) findStopBatchByRequest(ctx context.Context, requestID string) (StopBatchRecord, bool, error) {
	q := fmt.Sprintf(`SELECT stop_id, request_id, scope_hash, scope_kind,
		scope_run_id, scope_session_id, epoch, reason, created_at
		FROM stop_batches WHERE tenant_id = %s AND request_id = %s`,
		e.d.p(1), e.d.p(2))
	var (
		out                   StopBatchRecord
		rawStop, rawRun, rawS any
		rawEpoch              sql.NullInt64
		createdRaw            any
	)
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), requestID).Scan(
		&rawStop, &out.RequestID, &out.ScopeHash, &out.ScopeKind,
		&rawRun, &rawS, &rawEpoch, &out.Reason, &createdRaw)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return StopBatchRecord{}, false, nil
	}
	if err != nil {
		return StopBatchRecord{}, false, fmt.Errorf("store: read stop batch: %w", err)
	}
	out.TenantID = e.tenantID
	if out.StopID, err = uuidFromAny(rawStop); err != nil {
		return StopBatchRecord{}, false, err
	}
	if rawRun != nil {
		id, err := uuidFromAny(rawRun)
		if err != nil {
			return StopBatchRecord{}, false, err
		}
		if id != uuid.Nil {
			out.ScopeRunID = &id
		}
	}
	if rawS != nil {
		id, err := uuidFromAny(rawS)
		if err != nil {
			return StopBatchRecord{}, false, err
		}
		if id != uuid.Nil {
			out.ScopeSessionID = &id
		}
	}
	if rawEpoch.Valid {
		v := rawEpoch.Int64
		out.Epoch = &v
	}
	out.CreatedAt = e.scanTime(createdRaw)
	return out, true, nil
}

func (e *lcEngine) stopResultForBatch(ctx context.Context, batch StopBatchRecord) (StopResult, error) {
	q := fmt.Sprintf(`SELECT c.run_id, c.attempt_id, c.status_before, c.status_after,
		r.session_id, r.task_id, r.status
		FROM run_cancels c
		JOIN runs r ON r.tenant_id = c.tenant_id AND r.run_id = c.run_id
		WHERE c.tenant_id = %s AND c.stop_id = %s
		ORDER BY c.run_id`, e.d.p(1), e.d.p(2))
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(batch.StopID))
	if err != nil {
		return StopResult{}, fmt.Errorf("store: read stop targets: %w", err)
	}
	defer rows.Close()
	targets := make([]StopTarget, 0)
	for rows.Next() {
		var (
			rawRun, rawAttempt, rawSession, rawTask any
			before, after, current                  string
		)
		if err := rows.Scan(&rawRun, &rawAttempt, &before, &after, &rawSession, &rawTask, &current); err != nil {
			return StopResult{}, fmt.Errorf("store: scan stop target: %w", err)
		}
		runID, err := uuidFromAny(rawRun)
		if err != nil {
			return StopResult{}, err
		}
		sessionID, err := uuidFromAny(rawSession)
		if err != nil {
			return StopResult{}, err
		}
		taskID, err := uuidFromAny(rawTask)
		if err != nil {
			return StopResult{}, err
		}
		var attemptID *uuid.UUID
		if rawAttempt != nil {
			if aid, err := uuidFromAny(rawAttempt); err == nil && aid != uuid.Nil {
				attemptID = &aid
			}
		}
		targets = append(targets, StopTarget{
			RunID: runID, SessionID: sessionID, AttemptID: attemptID, TaskID: taskID,
			StatusBefore: before, StatusAfter: after, Status: current,
			Terminal: TerminalRunStatus(current),
		})
	}
	if err := rows.Err(); err != nil {
		return StopResult{}, err
	}
	epoch := int64(0)
	if batch.Epoch != nil {
		epoch = *batch.Epoch
	}
	scope := StopScope{Kind: batch.ScopeKind, RunID: batch.ScopeRunID, SessionID: batch.ScopeSessionID}
	scopeSessions, err := e.stopScopeSessionsForReplay(ctx, scope, epoch)
	if err != nil {
		return StopResult{}, err
	}
	return StopResult{StopID: batch.StopID, Epoch: epoch, Targets: targets, ScopeSessions: scopeSessions, Replayed: true}, nil
}

func (e *lcEngine) stopScopeSessionsForReplay(ctx context.Context, scope StopScope, epoch int64) ([]uuid.UUID, error) {
	if epoch <= 0 {
		return nil, nil
	}
	var sessionIDs []uuid.UUID
	if scope.Kind == StopScopeSessionSubtree && scope.SessionID != nil {
		set := make(map[uuid.UUID]struct{})
		if err := e.expandSessionSubtree(ctx, *scope.SessionID, set); err != nil {
			return nil, err
		}
		sessionIDs = sortedUUIDStrings(set)
	}
	return e.stopScopeSessions(ctx, scope, sessionIDs, epoch)
}

// stopScopeSessions lists the distinct sessions in the stop scope that had a
// Run created before the stop epoch (terminal Runs included). It is the
// renewal-notification projection: Targets excludes terminal Runs, but a
// zero-target stop over terminal targets still closes their session resources.
func (e *lcEngine) stopScopeSessions(ctx context.Context, scope StopScope, sessionIDs []uuid.UUID, epoch int64) ([]uuid.UUID, error) {
	args := []any{e.d.uuidArg(e.tenantID), epoch}
	where := fmt.Sprintf(`tenant_id = %s AND created_epoch < %s`, e.d.p(1), e.d.p(2))
	switch scope.Kind {
	case StopScopeRun:
		args = append(args, e.d.uuidArg(*scope.RunID))
		where += fmt.Sprintf(" AND run_id = %s", e.d.p(len(args)))
	case StopScopeRootRun:
		args = append(args, e.d.uuidArg(*scope.RunID))
		where += fmt.Sprintf(" AND root_run_id = %s", e.d.p(len(args)))
	case StopScopeSession:
		args = append(args, e.d.uuidArg(*scope.SessionID))
		where += fmt.Sprintf(" AND session_id = %s", e.d.p(len(args)))
	case StopScopeSessionSubtree:
		if len(sessionIDs) == 0 {
			return nil, nil
		}
		placeholders := make([]string, 0, len(sessionIDs))
		for _, sid := range sessionIDs {
			args = append(args, e.d.uuidArg(sid))
			placeholders = append(placeholders, e.d.p(len(args)))
		}
		where += " AND session_id IN (" + strings.Join(placeholders, ",") + ")"
	case StopScopeTenant:
		// tenant predicate already present
	default:
		return nil, ErrInvalidStopScope
	}
	q := fmt.Sprintf(`SELECT DISTINCT session_id FROM runs WHERE %s`, where)
	rows, err := e.tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: stop scope sessions: %w", err)
	}
	defer rows.Close()
	set := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var raw any
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		sid, err := uuidFromAny(raw)
		if err != nil {
			return nil, err
		}
		set[sid] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sortedUUIDStrings(set), nil
}

// stopTargetSessions resolves the scope's target session set (without locking
// yet); the caller locks each id ascending.
func (e *lcEngine) stopTargetSessions(ctx context.Context, scope StopScope, epoch int64) ([]uuid.UUID, error) {
	set := make(map[uuid.UUID]struct{})
	switch scope.Kind {
	case StopScopeRun:
		q := fmt.Sprintf(`SELECT session_id FROM runs WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2))
		var raw any
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*scope.RunID)).Scan(&raw); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return nil, ErrStopScopeNotFound
			}
			return nil, err
		}
		sid, err := uuidFromAny(raw)
		if err != nil {
			return nil, err
		}
		set[sid] = struct{}{}
	case StopScopeRootRun:
		q := fmt.Sprintf(`SELECT DISTINCT session_id FROM runs WHERE tenant_id = %s AND root_run_id = %s`,
			e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*scope.RunID))
		if err != nil {
			return nil, fmt.Errorf("store: root_run target sessions: %w", err)
		}
		for rows.Next() {
			var raw any
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, err
			}
			sid, err := uuidFromAny(raw)
			if err != nil {
				rows.Close()
				return nil, err
			}
			set[sid] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	case StopScopeSession:
		set[*scope.SessionID] = struct{}{}
	case StopScopeSessionSubtree:
		if err := e.expandSessionSubtree(ctx, *scope.SessionID, set); err != nil {
			return nil, err
		}
	case StopScopeTenant:
		q := fmt.Sprintf(`SELECT DISTINCT session_id FROM runs
			WHERE tenant_id = %s AND created_epoch < %s
			  AND status IN ('queued', 'pending', 'running', 'canceling')
			ORDER BY session_id`, e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), epoch)
		if err != nil {
			return nil, fmt.Errorf("store: tenant target sessions: %w", err)
		}
		for rows.Next() {
			var raw any
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, err
			}
			sid, err := uuidFromAny(raw)
			if err != nil {
				rows.Close()
				return nil, err
			}
			set[sid] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	default:
		return nil, ErrInvalidStopScope
	}
	out := sortedUUIDStrings(set)
	return out, nil
}

// expandSessionSubtree grows the set from the scope session through the
// persisted session edges: spawn_parent_session_id (primary), spawn_parent_run_id
// (run reference) and a Run's parent_run_id (creator run). A fork does not carry
// spawn lineage, so it is naturally excluded.
func (e *lcEngine) expandSessionSubtree(ctx context.Context, rootSession uuid.UUID, set map[uuid.UUID]struct{}) error {
	set[rootSession] = struct{}{}
	for pass := 0; pass <= 64; pass++ {
		snapshot := make([]uuid.UUID, 0, len(set))
		for id := range set {
			snapshot = append(snapshot, id)
		}
		sort.Slice(snapshot, func(i, j int) bool { return snapshot[i].String() < snapshot[j].String() })
		added := false
		for _, sid := range snapshot {
			// (a) direct session parent edge. `subagent_parent_session_id` is the
			// pre-durable projection written before spawn_parent_session_id
			// existed; including it keeps already-linked children stop-visible
			// without a migration backfill.
			q1 := fmt.Sprintf(`SELECT session_id FROM sessions
				WHERE tenant_id = %s AND (spawn_parent_session_id = %s
				      OR subagent_parent_session_id = %s)`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if err := e.collectSessionIDs(ctx, q1, set, &added, e.d.uuidArg(e.tenantID),
				e.d.uuidArg(sid), e.d.uuidArg(sid)); err != nil {
				return err
			}
			// (b) spawn parent run edge pointing at any Run of this session.
			q2 := fmt.Sprintf(`SELECT session_id FROM sessions
				WHERE tenant_id = %s AND spawn_parent_run_id IN
				      (SELECT run_id FROM runs WHERE tenant_id = %s AND session_id = %s)`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if err := e.collectSessionIDs(ctx, q2, set, &added, e.d.uuidArg(e.tenantID), e.d.uuidArg(e.tenantID), e.d.uuidArg(sid)); err != nil {
				return err
			}
			// (c) a Run whose direct creator parent_run_id is a Run of this session.
			q3 := fmt.Sprintf(`SELECT DISTINCT session_id FROM runs
				WHERE tenant_id = %s AND parent_run_id IN
				      (SELECT run_id FROM runs WHERE tenant_id = %s AND session_id = %s)`,
				e.d.p(1), e.d.p(2), e.d.p(3))
			if err := e.collectSessionIDs(ctx, q3, set, &added, e.d.uuidArg(e.tenantID), e.d.uuidArg(e.tenantID), e.d.uuidArg(sid)); err != nil {
				return err
			}
		}
		if len(set) > 64 {
			return ErrLineageTooDeep
		}
		if !added {
			return nil
		}
	}
	return ErrLineageTooDeep
}

func (e *lcEngine) collectSessionIDs(ctx context.Context, q string, set map[uuid.UUID]struct{}, added *bool, args ...any) error {
	rows, err := e.tx.Query(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("store: expand session subtree: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw any
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		sid, err := uuidFromAny(raw)
		if err != nil {
			return err
		}
		if _, ok := set[sid]; !ok {
			set[sid] = struct{}{}
			*added = true
		}
	}
	return rows.Err()
}

// lockStopCandidates locks and returns every non-terminal Run in scope whose
// created_epoch < E, ordered by run_id (the target set IS the locked candidate
// set, never an unlocked snapshot).
func (e *lcEngine) lockStopCandidates(ctx context.Context, scope StopScope, sessionIDs []uuid.UUID, epoch int64) ([]RunRecord, error) {
	var (
		where string
		args  []any
	)
	args = append(args, e.d.uuidArg(e.tenantID), epoch)
	where = fmt.Sprintf(`tenant_id = %s AND created_epoch < %s
		AND status IN ('queued', 'pending', 'running', 'canceling')`, e.d.p(1), e.d.p(2))
	switch scope.Kind {
	case StopScopeRun:
		args = append(args, e.d.uuidArg(*scope.RunID))
		where += fmt.Sprintf(" AND run_id = %s", e.d.p(len(args)))
	case StopScopeRootRun:
		args = append(args, e.d.uuidArg(*scope.RunID))
		where += fmt.Sprintf(" AND root_run_id = %s", e.d.p(len(args)))
	case StopScopeSession:
		args = append(args, e.d.uuidArg(*scope.SessionID))
		where += fmt.Sprintf(" AND session_id = %s", e.d.p(len(args)))
	case StopScopeSessionSubtree:
		if len(sessionIDs) == 0 {
			return nil, nil
		}
		placeholders := make([]string, 0, len(sessionIDs))
		for _, sid := range sessionIDs {
			args = append(args, e.d.uuidArg(sid))
			placeholders = append(placeholders, e.d.p(len(args)))
		}
		where += " AND session_id IN (" + strings.Join(placeholders, ",") + ")"
	case StopScopeTenant:
		// tenant predicate already present
	default:
		return nil, ErrInvalidStopScope
	}
	q := "SELECT " + lcRunColumns + " FROM runs WHERE " + where + " ORDER BY run_id"
	if !e.d.sqlite {
		q += " FOR UPDATE"
	}
	rows, err := e.tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: lock stop candidates: %w", err)
	}
	defer rows.Close()
	var out []RunRecord
	for rows.Next() {
		r, err := e.scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan stop candidate: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListRunCancels returns one stop batch's target rows (tests/diagnostics).
func (s *Store) ListRunCancels(ctx context.Context, tenantID, stopID uuid.UUID) ([]RunCancelRecord, error) {
	var out []RunCancelRecord
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		records := make([]RunCancelRecord, 0)
		q := fmt.Sprintf(`SELECT stop_id, run_id, attempt_id, epoch, status_before,
			status_after, reason, requested_at FROM run_cancels
			WHERE tenant_id = %s AND stop_id = %s ORDER BY run_id`, e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rec                     RunCancelRecord
				rawStop, rawRun, rawAtt any
				requestedRaw            any
			)
			if err := rows.Scan(&rawStop, &rawRun, &rawAtt, &rec.Epoch, &rec.StatusBefore,
				&rec.StatusAfter, &rec.Reason, &requestedRaw); err != nil {
				return err
			}
			rec.TenantID = e.tenantID
			if rec.StopID, err = uuidFromAny(rawStop); err != nil {
				return err
			}
			if rec.RunID, err = uuidFromAny(rawRun); err != nil {
				return err
			}
			if rawAtt != nil {
				if aid, err := uuidFromAny(rawAtt); err == nil && aid != uuid.Nil {
					rec.AttemptID = &aid
				}
			}
			rec.RequestedAt = e.scanTime(requestedRaw)
			records = append(records, rec)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out = records
		return nil
	})
	return out, err
}

// GetTenantStopEpoch reads a tenant's durable stop epoch (0 when the row has
// not been materialized yet).
func (s *Store) GetTenantStopEpoch(ctx context.Context, tenantID uuid.UUID) (int64, error) {
	var out int64
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		if err := e.ensureEpoch(ctx); err != nil {
			return err
		}
		q := fmt.Sprintf(`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = %s`, e.d.p(1))
		return e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID)).Scan(&out)
	})
	return out, err
}

// EnsureTenantStopEpoch materializes the tenant_stop_epochs row idempotently.
func (s *Store) EnsureTenantStopEpoch(ctx context.Context, tenantID uuid.UUID) error {
	return s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error { return e.ensureEpoch(ctx) })
}
