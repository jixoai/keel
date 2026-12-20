package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// spawnAttachFailure carries the placeholder Run id out of the transaction so
// the exported wrapper can roll the input transaction back and terminalize the
// placeholder in a separate transaction, as the attach contract requires.
type spawnAttachFailure struct {
	placeholderRunID uuid.UUID
	reason           string
}

func (e *spawnAttachFailure) Error() string {
	return "store: spawn attach deterministic failure: " + e.reason
}

// CreateSpawnPlaceholder creates the queued spawn placeholder Run and writes
// the child session's four lineage columns + active task pointer + spawn_state
// atomically (epoch shared lock -> session lock -> run insert). The child task
// card must already exist (EnsureChildCard / tasklog owns its ledger event).
func (s *Store) CreateSpawnPlaceholder(ctx context.Context, req SpawnPlaceholderRequest) (RunRecord, error) {
	if req.Kind == "" {
		req.Kind = RunKindSubagent
	}
	if req.Kind != RunKindSubagent && req.Kind != RunKindTeam {
		return RunRecord{}, fmt.Errorf("store: invalid spawn placeholder kind %q", req.Kind)
	}
	if req.TaskID == uuid.Nil || req.SpawnParentSessionID == uuid.Nil ||
		req.SpawnParentRunID == uuid.Nil || req.SpawnRootRunID == uuid.Nil {
		return RunRecord{}, ErrInvalidStopScope
	}
	var out RunRecord
	err := s.withRunCreationTx(ctx, req.TenantID, req.SessionID, func(e *lcEngine, epoch int64, state *SessionRunState) error {
		if state.StateOwner == StateOwnerExternal {
			return ErrExternalSession
		}
		if state.SpawnState != SpawnStateNone {
			return fmt.Errorf("store: spawn placeholder already exists (spawn_state=%s)", state.SpawnState)
		}
		if state.HeadRunID != nil {
			head, err := e.getRun(ctx, *state.HeadRunID, false)
			if err != nil && !errors.Is(err, ErrRunNotFound) && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
			if err == nil && !TerminalRunStatus(head.Status) {
				return fmt.Errorf("store: child session already has a non-terminal head run")
			}
		}
		if err := e.validateRunTask(ctx, state.SessionID, req.TaskID); err != nil {
			return err
		}
		// Parent session and parent/root runs are durable lineage facts.
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM sessions WHERE tenant_id = %s AND session_id = %s`,
			e.d.p(1), e.d.p(2))
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(req.SpawnParentSessionID)).Scan(&one); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrStopScopeNotFound
			}
			return err
		}
		parentRun, err := e.getRun(ctx, req.SpawnParentRunID, false)
		if err != nil {
			return err
		}
		rootRun, err := e.getRun(ctx, req.SpawnRootRunID, false)
		if err != nil {
			return err
		}
		if parentRun.SessionID != req.SpawnParentSessionID ||
			parentRun.RootRunID != req.SpawnRootRunID ||
			rootRun.RootRunID != req.SpawnRootRunID ||
			rootRun.RunID != req.SpawnRootRunID {
			return ErrStopRouteMismatch
		}
		if err := e.normalizeTerminalHeadLocked(ctx, state); err != nil {
			return err
		}
		runID := req.RunID
		if runID == uuid.Nil {
			runID = uuid.New()
		}
		now := e.now()
		insert := fmt.Sprintf(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
			queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
			start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
			queue_seq, memory_bytes, last_error, created_at, updated_at)
			VALUES (%s,%s,%s,%s,%s,'queued','spawn',NULL,%s,%s,%s,0,0,0,%s,0,NULL,NULL,0,NULL,%s,%s)`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7),
			e.d.p(8), e.d.p(9), e.d.p(10), e.d.p(11))
		if _, err := e.tx.Exec(ctx, insert,
			e.d.uuidArg(e.tenantID), e.d.uuidArg(runID), e.d.uuidArg(state.SessionID),
			e.d.uuidArg(req.TaskID), req.Kind, e.d.uuidArg(req.SpawnParentRunID),
			e.d.uuidArg(req.SpawnRootRunID), epoch, e.d.boolArg(false),
			e.d.timeArg(now), e.d.timeArg(now)); err != nil {
			return fmt.Errorf("store: create spawn placeholder: %w", err)
		}
		upd := fmt.Sprintf(`UPDATE sessions SET
			head_run_id = %s, last_run_id = %s, active_task_id = %s,
			lineage_root_run_id = %s, spawn_parent_session_id = %s,
			spawn_parent_run_id = %s, spawn_root_run_id = %s, spawn_state = 'pending',
			updated_at = %s
			WHERE tenant_id = %s AND session_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7),
			e.d.p(8), e.d.p(9), e.d.p(10))
		if _, err := e.tx.Exec(ctx, upd,
			e.d.uuidArg(runID), e.d.uuidArg(runID), e.d.uuidArg(req.TaskID),
			e.d.uuidArg(req.SpawnRootRunID), e.d.uuidArg(req.SpawnParentSessionID),
			e.d.uuidArg(req.SpawnParentRunID), e.d.uuidArg(req.SpawnRootRunID),
			e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID)); err != nil {
			return fmt.Errorf("store: link spawn session: %w", err)
		}
		out = RunRecord{
			TenantID: e.tenantID, RunID: runID, SessionID: state.SessionID, TaskID: req.TaskID,
			Kind: req.Kind, Status: RunStatusQueued, QueueReason: QueueReasonSpawn,
			ParentRunID: &req.SpawnParentRunID, RootRunID: req.SpawnRootRunID,
			CreatedEpoch: epoch, CreatedAt: now, UpdatedAt: now,
		}
		return nil
	})
	return out, err
}

// AttachSpawnInput attaches the child's first input to its pending spawn
// placeholder Run. The epoch shared lock is taken before the session lock and
// the spawn_state check precedes the guide/queue branches.
func (s *Store) AttachSpawnInput(ctx context.Context, req SpawnAttachRequest) (RunRecord, error) {
	var out RunRecord
	err := s.withRunCreationTx(ctx, req.TenantID, req.SessionID, func(e *lcEngine, epoch int64, state *SessionRunState) error {
		run, err := e.attachSpawnInputLocked(ctx, req.SessionID, req.InputSeq, state)
		if err != nil {
			return err
		}
		out = run
		return nil
	})
	if err != nil {
		var fail *spawnAttachFailure
		if errors.As(err, &fail) {
			if failErr := s.terminalizeSpawnPlaceholder(ctx, req.TenantID, req.SessionID, fail.placeholderRunID, CancelOutcomeSpawnAttachFail, "spawn attach failed"); failErr != nil {
				return RunRecord{}, errors.Join(ErrSpawnAttachFailed, failErr)
			}
			return RunRecord{}, ErrSpawnAttachFailed
		}
		return RunRecord{}, err
	}
	return out, nil
}

// isSpawnPlaceholder reports whether a Run has the spawn placeholder identity
// (the only Run an attach or timeout may touch).
func isSpawnPlaceholder(r RunRecord) bool {
	return (r.Kind == RunKindSubagent || r.Kind == RunKindTeam) &&
		r.QueueReason == QueueReasonSpawn && r.Status == RunStatusQueued && r.StartSeq == 0
}

// isSpawnRelated reports whether a Run is plausibly a corrupted spawn
// placeholder (but not a valid one): it must at least declare a spawn kind or
// spawn queue reason. A normal user/trigger/compaction head is never related.
func isSpawnRelated(r RunRecord) bool {
	return (r.Kind == RunKindSubagent || r.Kind == RunKindTeam) || r.QueueReason == QueueReasonSpawn
}

// attachSpawnInputLocked implements the session-locked attach branch. A
// deterministic failure returns *spawnAttachFailure (the caller rolls back and
// terminalizes the placeholder in a separate transaction); run_canceled /
// no-pending-placeholder are returned as typed sentinels without mutating the
// transaction further.
func (e *lcEngine) attachSpawnInputLocked(ctx context.Context, sessionID uuid.UUID, inputSeq int64, state *SessionRunState) (RunRecord, error) {
	if inputSeq < 0 {
		return RunRecord{}, fmt.Errorf("store: spawn attach input seq must be non-negative")
	}
	switch state.SpawnState {
	case SpawnStateCanceled:
		return RunRecord{}, ErrRunCanceled
	case SpawnStateNone, SpawnStateConsumed:
		return RunRecord{}, ErrNoSpawnPlaceholder
	}
	// Find the placeholder candidate (normally head_run_id; also look for a
	// queued/spawn row to terminalize on a head mismatch).
	var placeholder *RunRecord
	if state.HeadRunID != nil {
		r, err := e.getRun(ctx, *state.HeadRunID, true)
		if err != nil && !errors.Is(err, ErrRunNotFound) {
			return RunRecord{}, err
		}
		if err == nil && (isSpawnPlaceholder(r) || isSpawnRelated(r)) {
			placeholder = &r
		}
	}
	if placeholder == nil {
		q := fmt.Sprintf(`SELECT `+lcRunColumns+` FROM runs
			WHERE tenant_id = %s AND session_id = %s AND queue_reason = 'spawn'
			  AND status = 'queued' ORDER BY created_at, run_id LIMIT 1`,
			e.d.p(1), e.d.p(2))
		if r, err := e.scanRun(e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))); err == nil {
			if isSpawnRelated(r) {
				placeholder = &r
			}
		} else if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, ErrNotFound) {
			return RunRecord{}, err
		}
	}
	if placeholder != nil {
		// A stop already tombstoned the placeholder: never create a new Run.
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM run_cancels WHERE tenant_id = %s AND run_id = %s LIMIT 1`,
			e.d.p(1), e.d.p(2))
		err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(placeholder.RunID)).Scan(&one)
		if err == nil {
			if uerr := e.setSpawnState(ctx, sessionID, SpawnStateCanceled); uerr != nil {
				return RunRecord{}, uerr
			}
			state.SpawnState = SpawnStateCanceled
			return RunRecord{}, ErrRunCanceled
		}
		if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, ErrNotFound) {
			return RunRecord{}, err
		}
	}
	// Validate every attach invariant; any deterministic violation fails closed
	// by terminalizing the placeholder (separate transaction in the wrapper).
	if placeholder == nil || state.HeadRunID == nil || placeholder.RunID != *state.HeadRunID ||
		!isSpawnPlaceholder(*placeholder) {
		runID := uuid.Nil
		if placeholder != nil && isSpawnRelated(*placeholder) {
			runID = placeholder.RunID
		}
		return RunRecord{}, &spawnAttachFailure{placeholderRunID: runID, reason: "placeholder/head invariant violated"}
	}
	if err := e.validateRunTask(ctx, sessionID, placeholder.TaskID); err != nil {
		return RunRecord{}, &spawnAttachFailure{placeholderRunID: placeholder.RunID, reason: err.Error()}
	}
	now := e.now()
	cursor := inputSeq - 1
	if cursor < 0 {
		cursor = 0
	}
	upd := fmt.Sprintf(`UPDATE runs SET status = 'pending', queue_reason = NULL,
		queue_block_reason = NULL, start_seq = %s, cursor_seq = %s,
		read_watermark = %s, pending_input = %s, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s AND status = 'queued' AND queue_reason = 'spawn'`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7))
	tag, err := e.tx.Exec(ctx, upd, inputSeq, cursor, cursor, e.d.boolArg(true),
		e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(placeholder.RunID))
	if err != nil {
		return RunRecord{}, fmt.Errorf("store: promote spawn placeholder: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return RunRecord{}, &spawnAttachFailure{placeholderRunID: placeholder.RunID, reason: "placeholder changed status"}
	}
	usp := fmt.Sprintf(`UPDATE sessions SET spawn_state = 'consumed', updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, usp, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)); err != nil {
		return RunRecord{}, fmt.Errorf("store: consume spawn state: %w", err)
	}
	state.SpawnState = SpawnStateConsumed
	placeholder.Status = RunStatusPending
	placeholder.QueueReason = ""
	placeholder.StartSeq = inputSeq
	placeholder.CursorSeq = cursor
	placeholder.ReadWatermark = cursor
	placeholder.PendingInput = true
	placeholder.UpdatedAt = now
	return *placeholder, nil
}

func (e *lcEngine) setSpawnState(ctx context.Context, sessionID uuid.UUID, spawnState string) error {
	q := fmt.Sprintf(`UPDATE sessions SET spawn_state = %s, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	_, err := e.tx.Exec(ctx, q, spawnState, e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	return err
}

// CancelSpawnTimeout terminalizes an unstarted spawn placeholder (recovery
// sweep timeout) with outcome spawn_timeout, clears its queue fields, consumes
// spawn_state and applies the head rule in the same transaction.
func (s *Store) CancelSpawnTimeout(ctx context.Context, tenantID, sessionID uuid.UUID) (RunRecord, error) {
	var (
		out    RunRecord
		absent bool
	)
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		if state.SpawnState != SpawnStatePending {
			absent = true
			return nil
		}
		placeholderID := uuid.Nil
		if state.HeadRunID != nil {
			if r, err := e.getRun(ctx, *state.HeadRunID, false); err == nil && isSpawnRelated(r) {
				placeholderID = r.RunID
			}
		}
		if placeholderID == uuid.Nil {
			q := fmt.Sprintf(`SELECT run_id FROM runs
				WHERE tenant_id = %s AND session_id = %s AND queue_reason = 'spawn'
				  AND status = 'queued' ORDER BY created_at, run_id LIMIT 1`, e.d.p(1), e.d.p(2))
			var raw any
			if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)).Scan(&raw); err == nil {
				if id, parseErr := uuidFromAny(raw); parseErr == nil {
					placeholderID = id
				}
			}
		}
		if placeholderID == uuid.Nil {
			if err := e.setSpawnState(ctx, sessionID, SpawnStateCanceled); err != nil {
				return err
			}
			absent = true
			return nil
		}
		if err := e.terminalizePlaceholderLocked(ctx, sessionID, placeholderID, CancelOutcomeSpawnTimeout, "spawn placeholder timed out"); err != nil {
			return err
		}
		run, err := e.getRun(ctx, placeholderID, false)
		if err != nil {
			return err
		}
		out = run
		return nil
	})
	if err != nil {
		return RunRecord{}, err
	}
	if absent {
		return RunRecord{}, ErrNoSpawnPlaceholder
	}
	return out, nil
}

// terminalizeSpawnPlaceholder runs the deterministic attach-failure path in its
// own transaction (the failed input transaction has already rolled back).
func (s *Store) terminalizeSpawnPlaceholder(ctx context.Context, tenantID, sessionID, placeholderRunID uuid.UUID, outcome, detail string) error {
	return s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		if placeholderRunID == uuid.Nil && state.HeadRunID != nil {
			if r, err := e.getRun(ctx, *state.HeadRunID, false); err == nil && isSpawnRelated(r) {
				placeholderRunID = r.RunID
			}
		}
		if placeholderRunID == uuid.Nil {
			// The corruption case can have no run row at all: spawn_state still
			// becomes terminal so a later first input is refused.
			if state.SpawnState == SpawnStatePending {
				return e.setSpawnState(ctx, sessionID, SpawnStateCanceled)
			}
			return nil
		}
		return e.terminalizePlaceholderLocked(ctx, sessionID, placeholderRunID, outcome, detail)
	})
}

// terminalizePlaceholderLocked cancels a queued/pending spawn placeholder,
// writes run.canceled with the spawn-specific outcome, marks the session's
// spawn_state canceled and promotes/clears head if it was the head. The
// session row must already be locked in this transaction.
func (e *lcEngine) terminalizePlaceholderLocked(ctx context.Context, sessionID, runID uuid.UUID, outcome, detail string) error {
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		return err
	}
	run, err := e.getRun(ctx, runID, true)
	if err != nil {
		if errors.Is(err, ErrRunNotFound) {
			if state.SpawnState == SpawnStatePending {
				return e.setSpawnState(ctx, sessionID, SpawnStateCanceled)
			}
			return nil
		}
		return err
	}
	now := e.now()
	if !TerminalRunStatus(run.Status) {
		// A spawn placeholder is normally queued; tolerate pending corruption by
		// terminalizing it directly. Running spawn placeholders are invalid, so
		// fail without fabricating an attempt.
		if run.Status == RunStatusRunning || run.Status == RunStatusCanceling {
			return fmt.Errorf("store: spawn placeholder %s is %s, not queued", run.RunID, run.Status)
		}
		uq := fmt.Sprintf(`UPDATE runs SET status = 'canceled', queue_reason = NULL,
			queue_block_reason = NULL, last_error = COALESCE(NULLIF(%s, ''), last_error), updated_at = %s
			WHERE tenant_id = %s AND run_id = %s AND status IN ('queued', 'pending')`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		if _, err := e.tx.Exec(ctx, uq, detail, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return fmt.Errorf("store: cancel spawn placeholder: %w", err)
		}
		payload, err := jsonPayload(map[string]any{
			"runId":        run.RunID.String(),
			"taskId":       run.TaskID.String(),
			"status":       "canceled",
			"statusBefore": run.Status,
			"statusAfter":  "canceled",
			"outcome":      outcome,
		})
		if err != nil {
			return err
		}
		if _, err := e.insertEventLocked(ctx, sessionID, "run.canceled", payload,
			"run-canceled:"+run.RunID.String(), now); err != nil {
			return err
		}
		// Cancel any session queue row defensively (a spawn placeholder normally
		// has none).
		qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
			WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
		if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return err
		}
	}
	if state.SpawnState == SpawnStatePending {
		if err := e.setSpawnState(ctx, sessionID, SpawnStateCanceled); err != nil {
			return err
		}
		state.SpawnState = SpawnStateCanceled
	}
	if state.HeadRunID != nil && *state.HeadRunID == run.RunID {
		return e.promoteHeadLocked(ctx, &state, "spawn_"+outcome)
	}
	return nil
}
