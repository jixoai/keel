package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// Run/attempt history retention defaults. Non-terminal Runs/Attempts and their
// queue rows are never pruned; terminal history keeps an audit window of 90
// days (configurable, minimum 30), batches process a tenant in bounded pages,
// and a retained stop batch keeps its replay identity for at least
// max(stopReplayWindow, 24h).
const (
	RunRetentionDefault  = 90 * 24 * time.Hour
	RunRetentionMinimum  = 30 * 24 * time.Hour
	StopReplayWindowMin  = 24 * time.Hour
	PruneRunBatchDefault = 500
)

// PruneRunHistoryOptions tunes retention. Retention=0 uses 90d (values below
// 30d are clamped to the minimum); StopReplayWindow=0 uses 24h (the effective
// window is always max(configured, 24h)); BatchSize caps runs considered in
// one transaction.
type PruneRunHistoryOptions struct {
	Retention        time.Duration
	StopReplayWindow time.Duration
	BatchSize        int
}

// PruneRunHistoryResult counts what one retention transaction removed.
type PruneRunHistoryResult struct {
	Runs        int64
	Attempts    int64
	Cancels     int64
	StopBatches int64
	QueueRows   int64
	Skipped     int64
}

func normalizePruneOptions(opts PruneRunHistoryOptions) PruneRunHistoryOptions {
	if opts.Retention == 0 {
		opts.Retention = RunRetentionDefault
	}
	if opts.Retention < RunRetentionMinimum {
		opts.Retention = RunRetentionMinimum
	}
	if opts.StopReplayWindow < StopReplayWindowMin {
		opts.StopReplayWindow = StopReplayWindowMin
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = PruneRunBatchDefault
	}
	return opts
}

// PruneRunHistory removes expired terminal history for one tenant in FK-safe
// order. Every guard is evaluated before any child row of a candidate Run is
// deleted; a guarded Run keeps its whole cluster (queue/attempts/cancels).
func (s *Store) PruneRunHistory(ctx context.Context, tenantID uuid.UUID, opts PruneRunHistoryOptions) (PruneRunHistoryResult, error) {
	opts = normalizePruneOptions(opts)
	var out PruneRunHistoryResult
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		res, err := e.pruneRunHistory(ctx, opts)
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

func (e *lcEngine) pruneRunHistory(ctx context.Context, opts PruneRunHistoryOptions) (PruneRunHistoryResult, error) {
	var out PruneRunHistoryResult
	now := e.now()
	cutoff := now.Add(-opts.Retention)
	replayCutoff := now.Add(-opts.StopReplayWindow)

	// 1. Delete eligible stop batches together with their run_cancels. A batch
	// stays while its replay window is open, while any target Run is still
	// inside the retention window, or while its scope_run_id Run is still inside
	// the retention window (empty/run-scoped batches therefore protect the Run).
	type batchRow struct {
		stopID     uuid.UUID
		scopeRunID *uuid.UUID
		createdAt  time.Time
	}
	q := fmt.Sprintf(`SELECT stop_id, scope_run_id, created_at FROM stop_batches
		WHERE tenant_id = %s ORDER BY created_at, stop_id`, e.d.p(1))
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: list stop batches for retention: %w", err)
	}
	var batches []batchRow
	for rows.Next() {
		var (
			rawStop, rawScope any
			createdRaw        any
		)
		if err := rows.Scan(&rawStop, &rawScope, &createdRaw); err != nil {
			rows.Close()
			return out, err
		}
		stopID, err := uuidFromAny(rawStop)
		if err != nil {
			rows.Close()
			return out, err
		}
		b := batchRow{stopID: stopID, createdAt: e.scanTime(createdRaw)}
		if rawScope != nil {
			if sid, err := uuidFromAny(rawScope); err == nil && sid != uuid.Nil {
				b.scopeRunID = &sid
			}
		}
		batches = append(batches, b)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	for _, b := range batches {
		if !b.createdAt.Before(replayCutoff) {
			continue
		}
		// Lock every Run the batch references through run_cancels or its
		// scope_run_id (session -> run order, matching RequeueRun and Run
		// creation) before deciding. A target Run that is still live/recent or
		// protected by lineage or another retained batch keeps the whole batch
		// and its tombstones; otherwise deleting the batch would strip a guarded
		// Run's durable cancel fence.
		ids := make([]uuid.UUID, 0, 4)
		seenIDs := make(map[uuid.UUID]struct{}, 4)
		if b.scopeRunID != nil {
			seenIDs[*b.scopeRunID] = struct{}{}
			ids = append(ids, *b.scopeRunID)
		}
		qr := fmt.Sprintf(`SELECT run_id FROM run_cancels WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, qr, e.d.uuidArg(e.tenantID), e.d.uuidArg(b.stopID))
		if err != nil {
			return out, fmt.Errorf("store: list stop batch target runs: %w", err)
		}
		for rows.Next() {
			var raw any
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return out, err
			}
			rid, err := uuidFromAny(raw)
			if err != nil {
				rows.Close()
				return out, err
			}
			if _, dup := seenIDs[rid]; dup {
				continue
			}
			seenIDs[rid] = struct{}{}
			ids = append(ids, rid)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return out, err
		}
		rows.Close()
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		locked, err := e.lockRunsForRetention(ctx, ids)
		if err != nil {
			return out, err
		}
		keep := false
		for _, rid := range ids {
			run, ok := locked[rid]
			if !ok {
				continue
			}
			// Any target or scope Run still live, nonterminal or inside the
			// retention window keeps the batch.
			if !TerminalRunStatus(run.Status) || !run.UpdatedAt.Before(cutoff) {
				keep = true
				break
			}
			guarded, err := e.runRetentionGuardedExcludingStop(ctx, rid, b.stopID)
			if err != nil {
				return out, err
			}
			if guarded {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		dc := fmt.Sprintf(`DELETE FROM run_cancels WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2))
		tag, err := e.tx.Exec(ctx, dc, e.d.uuidArg(e.tenantID), e.d.uuidArg(b.stopID))
		if err != nil {
			return out, fmt.Errorf("store: delete expired run cancels: %w", err)
		}
		out.Cancels += tag.RowsAffected()
		db := fmt.Sprintf(`DELETE FROM stop_batches WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2))
		tag, err = e.tx.Exec(ctx, db, e.d.uuidArg(e.tenantID), e.d.uuidArg(b.stopID))
		if err != nil {
			return out, fmt.Errorf("store: delete expired stop batch: %w", err)
		}
		out.StopBatches += tag.RowsAffected()
	}

	// 2. Prune terminal Runs leaf-first in bounded, cursor-paginated passes.
	// Each pass visits every expired terminal candidate once (no first-page
	// starvation); a pass with progress repeats so a parent unblocked by a leaf
	// deleted earlier is visited on the next pass. A pass with no progress
	// terminates the sweep.
	for pass := 0; pass < 64; pass++ {
		progress := false
		var (
			haveCursor bool
			cursorAt   time.Time
			cursorID   uuid.UUID
		)
		for {
			var qc string
			var args []any
			if haveCursor {
				qc = fmt.Sprintf(`SELECT run_id, updated_at FROM runs
					WHERE tenant_id = %s AND status IN ('done', 'failed', 'canceled')
					  AND updated_at < %s
					  AND (updated_at > %s OR (updated_at = %s AND run_id > %s))
					ORDER BY updated_at, run_id LIMIT %s`,
					e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
				args = []any{e.d.uuidArg(e.tenantID), e.d.timeArg(cutoff),
					e.d.timeArg(cursorAt), e.d.timeArg(cursorAt), e.d.uuidArg(cursorID), opts.BatchSize}
			} else {
				qc = fmt.Sprintf(`SELECT run_id, updated_at FROM runs
					WHERE tenant_id = %s AND status IN ('done', 'failed', 'canceled')
					  AND updated_at < %s
					ORDER BY updated_at, run_id LIMIT %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				args = []any{e.d.uuidArg(e.tenantID), e.d.timeArg(cutoff), opts.BatchSize}
			}
			rows, err := e.tx.Query(ctx, qc, args...)
			if err != nil {
				return out, fmt.Errorf("store: select retention candidates: %w", err)
			}
			type candidate struct {
				runID uuid.UUID
				at    time.Time
			}
			var candidates []candidate
			for rows.Next() {
				var raw any
				var rawAt any
				if err := rows.Scan(&raw, &rawAt); err != nil {
					rows.Close()
					return out, err
				}
				id, err := uuidFromAny(raw)
				if err != nil {
					rows.Close()
					return out, err
				}
				candidates = append(candidates, candidate{runID: id, at: e.scanTime(rawAt)})
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return out, err
			}
			rows.Close()
			if len(candidates) == 0 {
				break
			}
			for _, cand := range candidates {
				cursorAt, cursorID, haveCursor = cand.at, cand.runID, true
				guarded, err := e.runRetentionGuarded(ctx, cand.runID)
				if err != nil {
					return out, err
				}
				if guarded {
					out.Skipped++
					continue
				}
				deleted, res, err := e.pruneRunCluster(ctx, cand.runID, cutoff)
				if err != nil {
					return out, err
				}
				if deleted {
					progress = true
					out.Runs += res.Runs
					out.Attempts += res.Attempts
					out.Cancels += res.Cancels
					out.QueueRows += res.QueueRows
				}
			}
		}
		if !progress {
			break
		}
	}
	return out, nil
}

// runRetentionGuarded evaluates every guard before any child row is touched.
// The candidate itself is excluded from the parent/root reference check (a
// top-level Run's root_run_id is itself), while other surviving Runs — including
// terminal Runs still inside the audit window — protect it. A retained stop
// batch protects the Run through run_cancels or stop_batches.scope_run_id.
func (e *lcEngine) runRetentionGuarded(ctx context.Context, runID uuid.UUID) (bool, error) {
	return e.runRetentionGuardedExcludingStop(ctx, runID, uuid.Nil)
}

// runRetentionGuardedExcludingStop evaluates the guards for one Run while
// ignoring the stop batch currently being retired (a batch never protects
// itself from its own retention decision). Every other retained batch targeting
// the Run or naming it as scope_run_id still protects it, as does any surviving
// lineage reference.
func (e *lcEngine) runRetentionGuardedExcludingStop(ctx context.Context, runID, excludeStop uuid.UUID) (bool, error) {
	var n int64
	q1 := fmt.Sprintf(`SELECT count(*) FROM runs
		WHERE tenant_id = %s AND run_id <> %s
		  AND (parent_run_id = %s OR root_run_id = %s)`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	if err := e.tx.QueryRow(ctx, q1, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
		e.d.uuidArg(runID), e.d.uuidArg(runID)).Scan(&n); err != nil {
		return false, fmt.Errorf("store: retention lineage guard: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	q2 := fmt.Sprintf(`SELECT count(*) FROM run_cancels WHERE tenant_id = %s AND run_id = %s AND stop_id <> %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if err := e.tx.QueryRow(ctx, q2, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
		e.d.uuidArg(excludeStop)).Scan(&n); err != nil {
		return false, fmt.Errorf("store: retention cancel guard: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	q3 := fmt.Sprintf(`SELECT count(*) FROM stop_batches WHERE tenant_id = %s AND scope_run_id = %s AND stop_id <> %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if err := e.tx.QueryRow(ctx, q3, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
		e.d.uuidArg(excludeStop)).Scan(&n); err != nil {
		return false, fmt.Errorf("store: retention scope-batch guard: %w", err)
	}
	return n > 0, nil
}

// lockRunsForRetention locks the sessions and Runs of a retention candidate
// set in the fixed order sessions -> runs (sorted keys), matching RequeueRun
// and Run creation so a concurrent resume cannot revive a terminal Run between
// the guard check and the delete. Runs that no longer exist are omitted.
func (e *lcEngine) lockRunsForRetention(ctx context.Context, runIDs []uuid.UUID) (map[uuid.UUID]RunRecord, error) {
	out := make(map[uuid.UUID]RunRecord, len(runIDs))
	type loc struct {
		runID     uuid.UUID
		sessionID uuid.UUID
	}
	locs := make([]loc, 0, len(runIDs))
	for _, runID := range runIDs {
		var raw any
		q := fmt.Sprintf(`SELECT session_id FROM runs WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2))
		err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&raw)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("store: locate retention run session: %w", err)
		}
		sid, err := uuidFromAny(raw)
		if err != nil {
			return nil, err
		}
		locs = append(locs, loc{runID: runID, sessionID: sid})
	}
	sort.Slice(locs, func(i, j int) bool {
		if locs[i].sessionID != locs[j].sessionID {
			return locs[i].sessionID.String() < locs[j].sessionID.String()
		}
		return locs[i].runID.String() < locs[j].runID.String()
	})
	lockedSessions := make(map[uuid.UUID]bool, len(locs))
	for _, l := range locs {
		if lockedSessions[l.sessionID] {
			continue
		}
		if _, err := e.lockSession(ctx, l.sessionID); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
				continue
			}
			return nil, fmt.Errorf("store: lock retention session: %w", err)
		}
		lockedSessions[l.sessionID] = true
	}
	sort.Slice(locs, func(i, j int) bool { return locs[i].runID.String() < locs[j].runID.String() })
	for _, l := range locs {
		run, err := e.getRun(ctx, l.runID, true)
		if errors.Is(err, ErrRunNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("store: lock retention run: %w", err)
		}
		out[l.runID] = run
	}
	return out, nil
}

// pruneRunCluster deletes one unguarded terminal Run in FK order:
// run_cancels -> session_run_queue -> run_attempts -> runs, then clears session
// pointers to it. No cascade is assumed anywhere.
func (e *lcEngine) pruneRunCluster(ctx context.Context, runID uuid.UUID, cutoff time.Time) (bool, PruneRunHistoryResult, error) {
	var out PruneRunHistoryResult
	// Resolve and lock session -> Run before re-checking. A concurrent
	// RequeueRun takes the same locks, so it either commits first (the Run is
	// no longer terminal and we skip) or waits until the cluster is gone.
	var rawSession any
	q0 := fmt.Sprintf(`SELECT session_id FROM runs WHERE tenant_id = %s AND run_id = %s`,
		e.d.p(1), e.d.p(2))
	if err := e.tx.QueryRow(ctx, q0, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&rawSession); err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
			return false, out, nil
		}
		return false, out, fmt.Errorf("store: locate prune run session: %w", err)
	}
	sessionID, err := uuidFromAny(rawSession)
	if err != nil {
		return false, out, err
	}
	if _, err := e.lockSession(ctx, sessionID); err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return false, out, nil
		}
		return false, out, fmt.Errorf("store: lock prune session: %w", err)
	}
	run, err := e.getRun(ctx, runID, true)
	if errors.Is(err, ErrRunNotFound) {
		return false, out, nil
	}
	if err != nil {
		return false, out, err
	}
	if !TerminalRunStatus(run.Status) || !run.UpdatedAt.Before(cutoff) {
		return false, out, nil
	}
	// Re-evaluate guards with the session/Run locks held.
	guarded, err := e.runRetentionGuarded(ctx, runID)
	if err != nil {
		return false, out, err
	}
	if guarded {
		return false, out, nil
	}
	delCancels := fmt.Sprintf(`DELETE FROM run_cancels WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
	tag, err := e.tx.Exec(ctx, delCancels, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
	if err != nil {
		return false, out, fmt.Errorf("store: prune run cancels: %w", err)
	}
	out.Cancels += tag.RowsAffected()
	delQueue := fmt.Sprintf(`DELETE FROM session_run_queue WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
	tag, err = e.tx.Exec(ctx, delQueue, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
	if err != nil {
		return false, out, fmt.Errorf("store: prune run queue rows: %w", err)
	}
	out.QueueRows += tag.RowsAffected()
	delAttempts := fmt.Sprintf(`DELETE FROM run_attempts WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
	tag, err = e.tx.Exec(ctx, delAttempts, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
	if err != nil {
		return false, out, fmt.Errorf("store: prune run attempts: %w", err)
	}
	out.Attempts += tag.RowsAffected()
	delRun := fmt.Sprintf(`DELETE FROM runs WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
	tag, err = e.tx.Exec(ctx, delRun, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
	if err != nil {
		return false, out, fmt.Errorf("store: prune run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, out, nil
	}
	out.Runs++
	// Clear dangling session pointers to the pruned Run.
	clr1 := fmt.Sprintf(`UPDATE sessions SET head_run_id = NULL, updated_at = %s
		WHERE tenant_id = %s AND head_run_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, clr1, e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)); err != nil {
		return false, out, fmt.Errorf("store: clear session head pointer: %w", err)
	}
	clr2 := fmt.Sprintf(`UPDATE sessions SET last_run_id = NULL, updated_at = %s
		WHERE tenant_id = %s AND last_run_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, clr2, e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)); err != nil {
		return false, out, fmt.Errorf("store: clear session last pointer: %w", err)
	}
	return true, out, nil
}

// GetStopBatch reads one stop batch by request id (tests/diagnostics).
func (s *Store) GetStopBatch(ctx context.Context, tenantID uuid.UUID, requestID string) (StopBatchRecord, bool, error) {
	var (
		out   StopBatchRecord
		found bool
	)
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		b, ok, err := e.findStopBatchByRequest(ctx, requestID)
		if err != nil {
			return err
		}
		out, found = b, ok
		return nil
	})
	return out, found, err
}

// RunAttempts lists a Run's attempts in lease_epoch order (tests/diagnostics).
func (s *Store) RunAttempts(ctx context.Context, tenantID, runID uuid.UUID) ([]RunAttemptRecord, error) {
	out := make([]RunAttemptRecord, 0)
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		q := fmt.Sprintf(`SELECT attempt_id, run_id, owner, lease_epoch, status,
			lease_until, loadout_id, loadout_revision, loadout_generation, outcome,
			ended_at FROM run_attempts
			WHERE tenant_id = %s AND run_id = %s ORDER BY lease_epoch, attempt_id`,
			e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rec                RunAttemptRecord
				rawAtt, rawRun     any
				leaseRaw, endedRaw any
			)
			if err := rows.Scan(&rawAtt, &rawRun, &rec.Owner, &rec.LeaseEpoch, &rec.Status,
				&leaseRaw, &rec.LoadoutID, &rec.LoadoutRevision, &rec.LoadoutGeneration,
				&rec.Outcome, &endedRaw); err != nil {
				return err
			}
			rec.TenantID = e.tenantID
			if rec.AttemptID, err = uuidFromAny(rawAtt); err != nil {
				return err
			}
			if rec.RunID, err = uuidFromAny(rawRun); err != nil {
				return err
			}
			rec.LeaseUntil = e.scanNullTime(leaseRaw)
			rec.EndedAt = e.scanNullTime(endedRaw)
			out = append(out, rec)
		}
		return rows.Err()
	})
	return out, err
}

func (e *lcEngine) scanNullTime(v any) *time.Time {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case time.Time:
		if t.IsZero() {
			return nil
		}
		u := t.UTC()
		return &u
	case *time.Time:
		if t == nil || t.IsZero() {
			return nil
		}
		u := t.UTC()
		return &u
	case sql.NullTime:
		if !t.Valid || t.Time.IsZero() {
			return nil
		}
		u := t.Time.UTC()
		return &u
	case int64:
		if t == 0 {
			return nil
		}
		u := time.UnixMicro(t).UTC()
		return &u
	case sql.NullInt64:
		if !t.Valid || t.Int64 == 0 {
			return nil
		}
		u := time.UnixMicro(t.Int64).UTC()
		return &u
	}
	return nil
}

// PruneRunHistoryAllTenants runs one retention pass over every tenant the
// store knows (tenant catalog on PostgreSQL, initialized tenant files on
// SQLite). It is the production scheduler's entry point; a failure on one
// tenant does not stop the others, and the returned error joins them.
func (s *Store) PruneRunHistoryAllTenants(ctx context.Context, opts PruneRunHistoryOptions) (PruneRunHistoryResult, error) {
	var tenants []uuid.UUID
	if s.sqlite != nil {
		ids, err := s.ListInitializedTenantIDs(ctx)
		if err != nil {
			return PruneRunHistoryResult{}, err
		}
		tenants = ids
	} else {
		records, err := s.ListTenants(ctx)
		if err != nil {
			return PruneRunHistoryResult{}, err
		}
		for _, record := range records {
			tenants = append(tenants, record.TenantID)
		}
	}
	var (
		total PruneRunHistoryResult
		errs  []error
	)
	for _, tenantID := range tenants {
		res, err := s.PruneRunHistory(ctx, tenantID, opts)
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", tenantID, err))
			continue
		}
		total.Runs += res.Runs
		total.Attempts += res.Attempts
		total.Cancels += res.Cancels
		total.StopBatches += res.StopBatches
		total.QueueRows += res.QueueRows
		total.Skipped += res.Skipped
	}
	return total, errors.Join(errs...)
}

// RunRunHistoryRetention is the production retention loop: one sweep at boot,
// then every interval until ctx is cancelled. Housekeeping failures are logged
// and retried on the next tick; they never take the process down.
func (s *Store) RunRunHistoryRetention(ctx context.Context, interval time.Duration, log *slog.Logger) {
	if s == nil || interval <= 0 {
		interval = time.Hour
	}
	if log == nil {
		log = slog.Default()
	}
	sweep := func() {
		res, err := s.PruneRunHistoryAllTenants(ctx, PruneRunHistoryOptions{})
		if err != nil {
			log.Warn("run history retention", "err", err)
			return
		}
		if res.Runs > 0 || res.StopBatches > 0 {
			log.Info("run history retention pruned",
				"runs", res.Runs, "attempts", res.Attempts,
				"cancels", res.Cancels, "stop_batches", res.StopBatches,
				"queue_rows", res.QueueRows, "skipped", res.Skipped)
		}
	}
	sweep()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
