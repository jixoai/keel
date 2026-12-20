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

// RunMemoryEstimator resolves the memory estimate (bytes) for a session's next
// Run at claim admission. Nil or a non-positive result means "unknown" and is
// fail-closed on a memory-bounded group.
type RunMemoryEstimator func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)

// ClaimAdmissionOptions carries the optional runtime inputs of claim admission.
// Callers using the historical fixed argument list keep the defaults (a 30s
// placement lease and fail-closed unknown memory estimates).
type ClaimAdmissionOptions struct {
	PlacementTTL    time.Duration
	MemoryEstimator RunMemoryEstimator
}

func (e *lcEngine) readPlacementRow(ctx context.Context, sessionID uuid.UUID) (placementRow, bool, error) {
	return e.placementRow(ctx, sessionID, false)
}

// lockPlacementRow reads the session placement FOR UPDATE inside the claim
// transaction before any lease refresh/adoption or admission decision.
func (e *lcEngine) lockPlacementRow(ctx context.Context, sessionID uuid.UUID) (placementRow, bool, error) {
	return e.placementRow(ctx, sessionID, true)
}

func (e *lcEngine) placementRow(ctx context.Context, sessionID uuid.UUID, lock bool) (placementRow, bool, error) {
	q := fmt.Sprintf(`SELECT group_id, worker_id, epoch, lease_until
		FROM session_placement WHERE tenant_id = %s AND session_id = %s`,
		e.d.p(1), e.d.p(2))
	if lock {
		q = e.d.forUpdate(q)
	}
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

// ActiveSlotSQL is the one active-slot predicate shared by claim-time
// admission and the placement stores' capacity/usage/queue reads. A Run holds
// a tenant/group slot while pending or running, or while canceling with a live
// Attempt lease (a canceling Run whose attempt already expired/no longer
// exists holds no slot while recovery converges it). alias must be a trusted
// table alias and nowExpr a dialect SQL expression or placeholder.
func ActiveSlotSQL(alias, nowExpr string) string {
	return `(` + alias + `status IN ('pending', 'running') OR (` + alias + `status = 'canceling' AND EXISTS (
		SELECT 1 FROM run_attempts a
		 WHERE a.tenant_id = ` + alias + `tenant_id AND a.run_id = ` + alias + `run_id
		   AND a.status IN ('running', 'canceling')
		   AND a.lease_until IS NOT NULL AND a.lease_until > ` + nowExpr + `)))`
}

// activeSlotPredicate is the lifecycle-engine spelling of ActiveSlotSQL.
func activeSlotPredicate(alias string, now string) string {
	return ActiveSlotSQL(alias, now)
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
func AdmitPendingRunAtClaimTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID, runID uuid.UUID, workerID string, expectedPlacementEpoch int64, tenantLimit int, now time.Time, options ...ClaimAdmissionOptions) (PlacementClaimDecision, error) {
	var opt ClaimAdmissionOptions
	if len(options) > 0 {
		opt = options[0]
	}
	placementTTL := opt.PlacementTTL
	memoryEstimator := opt.MemoryEstimator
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
	if placementTTL <= 0 {
		placementTTL = 30 * time.Second
	}

	placement, found, err := e.lockPlacementRow(ctx, sessionID)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if !found {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementUnavailable, nil, now)
	}
	groupID := placement.groupID
	// Claim-time placement lease protocol:
	//   - an expired placement is adopted atomically by the claiming worker
	//     (new epoch + fresh lease), so a dead worker cannot strand a Run or
	//     cause an endless promote/block loop;
	//   - a live placement held by another worker blocks claim (its holder is
	//     the only eligible claimer; the global scan filters to eligible
	//     workers so other workers never churn the queue);
	//   - the live holder refreshes its own lease on every successful claim
	//     reservation, so an actively claiming worker never lets it lapse.
	if !placement.leaseTill.After(now) {
		newEpoch := placement.epoch + 1
		leaseUntil := now.Add(placementTTL)
		q := fmt.Sprintf(`UPDATE session_placement
			SET worker_id = %s, epoch = %s, lease_until = %s, updated_at = %s
			WHERE tenant_id = %s AND session_id = %s AND epoch = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7))
		if _, err := e.tx.Exec(ctx, q, workerID, newEpoch, e.d.timeArg(leaseUntil),
			e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), placement.epoch); err != nil {
			return PlacementClaimDecision{}, fmt.Errorf("store: adopt expired placement at claim: %w", err)
		}
		placement.workerID = workerID
		placement.epoch = newEpoch
		placement.leaseTill = leaseUntil
	} else {
		if placement.workerID != workerID {
			return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementLeaseHeld, &groupID, now)
		}
		if expectedPlacementEpoch > 0 && placement.epoch != expectedPlacementEpoch {
			return e.blockPendingPlacementLocked(ctx, run, QueueBlockPlacementEpochMismatch, &groupID, now)
		}
		if refreshed := now.Add(placementTTL); refreshed.After(placement.leaseTill) {
			q := fmt.Sprintf(`UPDATE session_placement
				SET lease_until = %s, updated_at = %s
				WHERE tenant_id = %s AND session_id = %s AND worker_id = %s AND epoch = %s`,
				e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
			if _, err := e.tx.Exec(ctx, q, e.d.timeArg(refreshed), e.d.timeArg(now),
				e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), workerID, placement.epoch); err != nil {
				return PlacementClaimDecision{}, fmt.Errorf("store: refresh placement lease at claim: %w", err)
			}
			placement.leaseTill = refreshed
		}
	}
	group, groupFound, err := e.readPlacementGroup(ctx, groupID)
	if err != nil {
		return PlacementClaimDecision{}, err
	}
	if !groupFound || group.status != "active" {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockGroupStatus, &groupID, now)
	}
	// Resolve and persist a memory-bounded group's estimate BEFORE any queue
	// transition. A queued Run must carry its estimate so the sweeper can later
	// promote it against the memory budget; an unknown estimate terminal-fails
	// at claim admission (fail-closed) instead of being queued forever. A Run
	// whose own estimate exceeds the whole group budget is unschedulable even
	// on an empty group and terminal-fails instead of becoming a blocked head.
	if group.memory > 0 {
		if run.MemoryBytes <= 0 && memoryEstimator != nil {
			estimate, estErr := memoryEstimator(ctx, e.tenantID, sessionID)
			if estErr != nil {
				return PlacementClaimDecision{}, fmt.Errorf("store: resolve run memory estimate: %w", estErr)
			}
			if estimate > 0 {
				q := fmt.Sprintf(`UPDATE runs SET memory_bytes = %s, updated_at = %s
					WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
				if _, err := e.tx.Exec(ctx, q, estimate, e.d.timeArg(now),
					e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)); err != nil {
					return PlacementClaimDecision{}, fmt.Errorf("store: persist run memory estimate: %w", err)
				}
				run.MemoryBytes = estimate
			}
		}
		if run.MemoryBytes <= 0 {
			if err := e.failAdmissionLocked(ctx, &state, run, "memory_estimate_unavailable", now); err != nil {
				return PlacementClaimDecision{}, err
			}
			return PlacementClaimDecision{
				Blocked: true, TerminalFailed: true, BlockReason: "memory_estimate_unavailable",
				GroupID: &groupID, PlacementEpoch: placement.epoch,
			}, nil
		}
		if run.MemoryBytes > group.memory {
			if err := e.failAdmissionLocked(ctx, &state, run, "memory_exceeds_group_limit", now); err != nil {
				return PlacementClaimDecision{}, err
			}
			return PlacementClaimDecision{
				Blocked: true, TerminalFailed: true, BlockReason: "memory_exceeds_group_limit",
				GroupID: &groupID, PlacementEpoch: placement.epoch,
			}, nil
		}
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
	if group.memory > 0 && groupMemory+run.MemoryBytes > group.memory {
		return e.blockPendingPlacementLocked(ctx, run, QueueBlockGroupMemory, &groupID, now)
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
	// A head without any placement cannot be admitted; promoting it into
	// pending would only bounce back to queued/placement forever. The
	// reconciler owns creating/adopting the placement fact.
	placement, placementFound, err := e.readPlacementRow(ctx, sessionID)
	if err != nil {
		return false, err
	}
	if !placementFound {
		return false, nil
	}
	var groupID *uuid.UUID
	if run.GroupID != nil {
		groupID = run.GroupID
	} else {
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
	// A terminal head may have a queued successor; promote/clear it before
	// creating anything, then return the promoted head (never a newly created
	// non-head queued Run the caller would stamp as active).
	if err := e.normalizeTerminalHeadLocked(ctx, &state); err != nil {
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

// ReleasePlacementHeadRunTx drops the session's unstarted head reservation
// (pending or queued with no unread input) as done, cancels its queue row and
// normalizes the now-terminal head so a queued successor is promoted (or the
// head pointer cleared) in the same transaction. It returns true when the head
// was released. The caller holds the tenant placement advisory lock (PG) or
// the SQLite writer transaction; this helper takes the shared stop epoch then
// session locks in the fixed order.
func ReleasePlacementHeadRunTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, now time.Time) (bool, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return false, err
	}
	if _, err := e.lockEpochShared(ctx); err != nil {
		return false, err
	}
	state, err := e.lockSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return false, nil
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
	if (run.Status != RunStatusPending && run.Status != RunStatusQueued) || run.PendingInput {
		return false, nil
	}
	now = e.now()
	q := fmt.Sprintf(`UPDATE runs SET status = 'done', queue_reason = NULL,
		queue_block_reason = NULL, queue_seq = NULL, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, q, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return false, fmt.Errorf("store: release placement head run: %w", err)
	}
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
		WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
	if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(run.RunID)); err != nil {
		return false, fmt.Errorf("store: cancel released queue row: %w", err)
	}
	if err := e.normalizeTerminalHeadLocked(ctx, &state); err != nil {
		return false, err
	}
	return true, nil
}
