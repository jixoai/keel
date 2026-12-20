package store

// Claim-time placement admission and promotion helpers.
//
// Placement no longer reserves a Run before the triggering input exists. The
// kernel commit creates the Run and its input in one transaction; the first
// claim is the sole reservation point. These helpers execute the 4.6 admission
// contract inside the caller's session/run-locked transaction (the caller has
// already taken the tenant placement advisory lock, or holds SQLite's
// BEGIN IMMEDIATE writer lock).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// PlacementClaimDecision is the outcome of one claim-time admission check.
// Blocked (or TerminalFailed) leaves the Run non-running with no Attempt; the
// caller commits the transition and answers "nothing claimable" without a busy
// loop. The Run stays the session head and is retried by the placement
// reconciler/promotion path.
type PlacementClaimDecision struct {
	Admitted       bool
	Blocked        bool
	BlockReason    string
	TerminalFailed bool
	GroupID        *uuid.UUID
	QueueSeq       *int64
	PlacementEpoch int64
}

type placementRow struct {
	groupID   uuid.UUID
	workerID  string
	epoch     int64
	leaseTill time.Time
}

func (e *lcEngine) readPlacementRow(ctx context.Context, sessionID uuid.UUID) (placementRow, bool, error) {
	q := fmt.Sprintf(`SELECT group_id, worker_id, epoch, lease_until
		FROM session_placement WHERE tenant_id = %s AND session_id = %s`,
		e.d.p(1), e.d.p(2))
	var (
		rawGroup any
		row      placementRow
		leaseRaw any
	)
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)).
		Scan(&rawGroup, &row.workerID, &row.epoch, &leaseRaw)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return placementRow{}, false, nil
	}
	if err != nil {
		return placementRow{}, false, fmt.Errorf("store: read session placement: %w", err)
	}
	if row.groupID, err = uuidFromAny(rawGroup); err != nil {
		return placementRow{}, false, err
	}
	row.leaseTill = e.scanTime(leaseRaw)
	return row, true, nil
}

type placementGroupRow struct {
	maxRuns int
	memory  int64
	status  string
}

func (e *lcEngine) readPlacementGroup(ctx context.Context, groupID uuid.UUID) (placementGroupRow, bool, error) {
	q := fmt.Sprintf(`SELECT max_concurrent_runs, memory_limit_bytes, status
		FROM groups WHERE tenant_id = %s AND group_id = %s`, e.d.p(1), e.d.p(2))
	var row placementGroupRow
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(groupID)).
		Scan(&row.maxRuns, &row.memory, &row.status)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return placementGroupRow{}, false, nil
	}
	if err != nil {
		return placementGroupRow{}, false, fmt.Errorf("store: read placement group: %w", err)
	}
	return row, true, nil
}

// activeSlotPredicate counts pending/running Runs plus canceling Runs that
// still hold a live Attempt (task 3.9): a canceling Run whose attempt is already
// gone/expired holds no slot while recovery converges it.
func activeSlotPredicate(alias string, now string) string {
	return `(` + alias + `status IN ('pending', 'running') OR (` + alias + `status = 'canceling' AND EXISTS (
		SELECT 1 FROM run_attempts a
		 WHERE a.tenant_id = ` + alias + `tenant_id AND a.run_id = ` + alias + `run_id
		   AND a.status IN ('running', 'canceling')
		   AND a.lease_until IS NOT NULL AND a.lease_until > ` + now + `)))`
}

func (e *lcEngine) countActiveRuns(ctx context.Context, runID uuid.UUID, groupID *uuid.UUID, now time.Time) (tenantActive, groupActive int, groupMemory int64, err error) {
	q := fmt.Sprintf(`SELECT count(*) FROM runs r
		WHERE r.tenant_id = %s AND r.run_id <> %s AND `+activeSlotPredicate("r.", e.d.p(3)),
		e.d.p(1), e.d.p(2))
	if err = e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID), e.d.timeArg(now)).Scan(&tenantActive); err != nil {
		return 0, 0, 0, fmt.Errorf("store: count active tenant runs: %w", err)
	}
	if groupID == nil {
		return tenantActive, 0, 0, nil
	}
	q = fmt.Sprintf(`SELECT count(*), COALESCE(sum(r.memory_bytes), 0) FROM runs r
		WHERE r.tenant_id = %s AND r.run_id <> %s AND r.group_id = %s AND `+activeSlotPredicate("r.", e.d.p(4)),
		e.d.p(1), e.d.p(2), e.d.p(3))
	var mem sql.NullInt64
	if err = e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
		e.d.uuidArg(*groupID), e.d.timeArg(now)).Scan(&groupActive, &mem); err != nil {
		return 0, 0, 0, fmt.Errorf("store: count active group runs: %w", err)
	}
	if mem.Valid {
		groupMemory = mem.Int64
	}
	return tenantActive, groupActive, groupMemory, nil
}

func (e *lcEngine) nextPlacementQueueSeq(ctx context.Context) (int64, error) {
	if !e.d.sqlite {
		var seq int64
		if err := e.tx.QueryRow(ctx, `SELECT nextval('runs_queue_seq')`).Scan(&seq); err != nil {
			return 0, fmt.Errorf("store: allocate placement queue seq: %w", err)
		}
		return seq, nil
	}
	q := fmt.Sprintf(`INSERT INTO placement_sequence (tenant_id, next_seq) VALUES (%s, 1)
		ON CONFLICT (tenant_id) DO UPDATE SET next_seq = placement_sequence.next_seq + 1
		RETURNING next_seq`, e.d.p(1))
	var seq int64
	if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID)).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: allocate placement queue seq: %w", err)
	}
	return seq, nil
}

func (e *lcEngine) blockPendingPlacementLocked(ctx context.Context, run RunRecord, reason string, groupID *uuid.UUID, now time.Time) (PlacementClaimDecision, error) {
	var queueSeq *int64
	if groupID != nil {
		seq, err := e.nextPlacementQueueSeq(ctx)
		if err != nil {
			return PlacementClaimDecision{}, err
		}
		queueSeq = &seq
	}
	q := fmt.Sprintf(`UPDATE runs SET status = 'queued', queue_reason = 'placement',
		queue_block_reason = %s, group_id = %s, queue_seq = %s, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s AND status = 'pending'`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
	if _, err := e.tx.Exec(ctx, q, reason, e.d.uuidPtrArg(groupID), e.d.int64PtrArg(queueSeq),
		e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return PlacementClaimDecision{}, fmt.Errorf("store: queue pending run for placement: %w", err)
	}
	return PlacementClaimDecision{
		Blocked: true, BlockReason: reason, GroupID: groupID, QueueSeq: queueSeq,
	}, nil
}

// AdmitPendingRunAtClaimTx applies the claim-time placement contract to one
// pending head Run. The caller holds the session and Run locks (and the tenant
// placement advisory lock on PostgreSQL). On a retryable block the Run becomes
// queued/placement with its block reason and no Attempt; a missing/unknown
// memory estimate terminalizes the Run failed via run.admission_failed instead
// of queueing it forever. On admission the caller proceeds to pending→running
// and inserts the Attempt in the same transaction.
func AdmitPendingRunAtClaimTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID, runID uuid.UUID, workerID string, expectedPlacementEpoch int64, tenantLimit int, now time.Time) (PlacementClaimDecision, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	run, err := e.getRun(ctx, runID, false)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if run.Status != RunStatusPending {
		return PlacementClaimDecision{}, fmt.Errorf("store: claim admission requires pending run, got %q", run.Status)
	}
	state, err := e.lockSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return PlacementClaimDecision{}, ErrNoSession
		}
		return PlacementClaimDecision{}, err
	}

	placement, found, err := e.readPlacementRow(ctx, sessionID)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if !found {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementUnavailable, nil, now)
	}
	groupID := placement.groupID
	// Fixed order: missing -> expired -> other worker -> epoch mismatch.
	if !placement.leaseTill.After(now) {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementLeaseExpired, &groupID, now)
	}
	if placement.workerID != workerID {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementLeaseHeld, &groupID, now)
	}
	if expectedPlacementEpoch > 0 && placement.epoch != expectedPlacementEpoch {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementEpochMismatch, &groupID, now)
	}
	group, groupFound, err := e.readPlacementGroup(ctx, groupID)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if !groupFound || group.status != "active" {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockGroupStatus, &groupID, now)
	}
	tenantActive, groupActive, groupMemory, err := e.countActiveRuns(ctx, runID, &groupID, now)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if tenantLimit > 0 && tenantActive >= tenantLimit {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockTenantQuota, &groupID, now)
	}
	if group.maxRuns > 0 && groupActive >= group.maxRuns {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockGroupConcurrency, &groupID, now)
	}
	if group.memory > 0 {
		if run.MemoryBytes <= 0 {
			// Unknown estimate is unschedulable, not queueable: fail the Run in
			// this same transaction (no attempt, head/queue convergence).
			if err := e.failAdmissionLocked(ctx, &state, run, "memory_estimate_unavailable", now); err != nil {
				return PlacementClaimDecision{}, err
			}
			return PlacementClaimDecision{
				Blocked: true, TerminalFailed: true, BlockReason: "memory_estimate_unavailable",
				GroupID: &groupID, PlacementEpoch: placement.epoch,
			}, nil
		}
		if groupMemory+run.MemoryBytes > group.memory {
			return e.blockPendingPlacementLocked(ctx, run, QueueBlockGroupMemory, &groupID, now)
		}
	}
	return PlacementClaimDecision{
		Admitted: true, GroupID: &groupID, PlacementEpoch: placement.epoch,
	}, nil
}

// PromotePlacementQueuedTx promotes the head placement-queued Run of one
// session back to pending when a placement slot is available. Promotion never
// starts a Run: the next claim re-runs the full admission contract. The caller
// holds the session lock (and placement synchronization).
func PromotePlacementQueuedTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, tenantLimit int, now time.Time) (bool, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return false, err
	}
	state, err := e.lockSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return false, ErrNoSession
		}
		return false, err
	}
	if state.HeadRunID == nil {
		return false, nil
	}
	run, err := e.getRun(ctx, *state.HeadRunID, true)
	if errors.Is(err, ErrRunNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if run.Status != RunStatusQueued || run.QueueReason != QueueReasonPlacement {
		return false, nil
	}
	var groupID *uuid.UUID
	if run.GroupID != nil {
		groupID = run.GroupID
	} else {
		placement, found, err := e.readPlacementRow(ctx, sessionID)
		if err != nil {
			return false, err
		}
		if !found {
			return false, nil
		}
		id := placement.groupID
		groupID = &id
		if _, err := e.tx.Exec(ctx,
			fmt.Sprintf(`UPDATE runs SET group_id = %s WHERE tenant_id = %s AND run_id = %s`,
				e.d.p(1), e.d.p(2), e.d.p(3)),
			e.d.uuidArg(id), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return false, fmt.Errorf("store: fill placement group: %w", err)
		}
	}
	group, found, err := e.readPlacementGroup(ctx, *groupID)
	if err != nil {
		return false, err
	}
	if !found || group.status != "active" {
		return false, nil
	}
	tenantActive, groupActive, groupMemory, err := e.countActiveRuns(ctx, run.RunID, groupID, now)
	if err != nil {
		return false, err
	}
	if tenantLimit > 0 && tenantActive >= tenantLimit {
		return false, nil
	}
	if group.maxRuns > 0 && groupActive >= group.maxRuns {
		return false, nil
	}
	if group.memory > 0 && (run.MemoryBytes <= 0 || groupMemory+run.MemoryBytes > group.memory) {
		return false, nil
	}
	if run.QueueSeq == nil {
		seq, err := e.nextPlacementQueueSeq(ctx)
		if err != nil {
			return false, err
		}
		run.QueueSeq = &seq
	}
	q := fmt.Sprintf(`UPDATE runs SET status = 'pending', queue_reason = NULL,
		queue_block_reason = NULL, group_id = %s, queue_seq = %s, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s AND status = 'queued' AND queue_reason = 'placement'`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
	if _, err := e.tx.Exec(ctx, q, e.d.uuidArg(*groupID), e.d.int64PtrArg(run.QueueSeq),
		e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return false, fmt.Errorf("store: promote placement queued run: %w", err)
	}
	return true, nil
}

// EnsurePlacementHeadRunTx returns the session's non-terminal head Run, creating
// one pending Run through the lifecycle engine (open card validation, immutable
// identity, head/queue rules and task.created ledger projection) when the
// session has no head or its head is terminal. It replaces the old placement
// adapter that inserted raw runs and raw task_cards behind tasklog's back.
//
// Production input paths no longer call per-session AdmitRun (claim is the sole
// reservation point); this helper keeps the explicit placement test/facility
// APIs head-aware and ledger-consistent.
func EnsurePlacementHeadRunTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, now time.Time) (RunRecord, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return RunRecord{}, err
	}
	// Lock order: shared stop epoch before the session row (the same order as
	// BeginStop and kernel input creation); any caller-held placement advisory
	// lock precedes both.
	epoch, err := e.lockEpochShared(ctx)
	if err != nil {
		return RunRecord{}, err
	}
	state, err := e.lockSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return RunRecord{}, ErrNoSession
		}
		return RunRecord{}, err
	}
	if state.HeadRunID != nil {
		head, err := e.getRun(ctx, *state.HeadRunID, false)
		if err != nil && !errors.Is(err, ErrRunNotFound) {
			return RunRecord{}, err
		}
		if err == nil && !TerminalRunStatus(head.Status) {
			return head, nil
		}
	}
	card, err := e.findOrCreateSessionCardLocked(ctx, state, "")
	if err != nil {
		return RunRecord{}, err
	}
	created, err := e.createRunLocked(ctx, CreateRunRequest{
		TenantID: tenantID, SessionID: sessionID, TaskID: card.TaskID,
		Kind: RunKindUserTurn, PendingInput: false,
	}, epoch, &state)
	if err != nil {
		return RunRecord{}, err
	}
	return created.Run, nil
}
