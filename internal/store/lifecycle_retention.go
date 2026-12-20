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
// days (configurable, minimum 30), stop batches retire together with the Runs
// they protect once all are expired and unguarded, and a retained stop batch
// keeps its replay identity for at least max(stopReplayWindow, 24h).
const (
	RunRetentionDefault  = 90 * 24 * time.Hour
	RunRetentionMinimum  = 30 * 24 * time.Hour
	StopReplayWindowMin  = 24 * time.Hour
	PruneRunBatchDefault = 500
)

// PruneRunHistoryCursor resumes a tenant sweep after the last seed Run a
// previous page inspected. A guarded or deferred seed still advances the cursor,
// so a guarded oldest page can never pin a sweep to the same page forever.
type PruneRunHistoryCursor struct {
	UpdatedAt time.Time
	RunID     uuid.UUID
}

// PruneRunHistoryOptions tunes retention. Retention=0 uses 90d (values below
// 30d are clamped to the minimum); StopReplayWindow=0 uses 24h (the effective
// window is always max(configured, 24h)). BatchSize bounds the terminal Runs a
// single PruneRunHistory transaction locks and prunes, including stop batch
// cluster expansion (one lookahead seed row and BatchSize+1 target ids are read
// only to compute HasMore / detect an oversized batch; they are never locked or
// pruned). An old stop batch (or connected old-batch cluster) whose full
// target+scope set does not fit the remaining page budget is deferred (reported
// in DeferredBatches and logged by the scheduler) instead of expanding the
// transaction past BatchSize; raising BatchSize gives such a dedicated bounded
// pass enough room to retire it. Production callers repeat pages using
// NextCursor until HasMore is false (PruneRunHistoryAllTenants does this
// automatically with a per-sweep page cap).
type PruneRunHistoryOptions struct {
	Retention        time.Duration
	StopReplayWindow time.Duration
	BatchSize        int
	// Cursor resumes after a previous page; nil starts at the oldest expired Run.
	Cursor *PruneRunHistoryCursor
}

// PruneRunHistoryResult counts what one retention transaction removed and tells
// a caller how to continue the bounded sweep. HasMore/NextCursor advance past
// guarded or deferred seeds as well, so one guarded oldest page cannot pin a
// sweep; Capped is set by PruneRunHistoryAllTenants when a tenant hit the
// per-sweep page cap and still reported HasMore.
type PruneRunHistoryResult struct {
	Runs            int64
	Attempts        int64
	Cancels         int64
	StopBatches     int64
	QueueRows       int64
	Skipped         int64
	DeferredBatches int64
	HasMore         bool
	NextCursor      *PruneRunHistoryCursor
	Capped          bool
}

// PruneRunHistoryMaxPages bounds one tenant drain in
// PruneRunHistoryAllTenants so a huge backlog cannot occupy the scheduler
// indefinitely; hitting the cap is surfaced as Capped and logged, the affected
// tenant keeps HasMore=true, and the next sweep resumes from the oldest
// remaining expired Run.
const PruneRunHistoryMaxPages = 1024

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

// PruneRunHistory removes one bounded page of expired terminal history for one
// tenant in FK-safe order. Pass the previous page's NextCursor while HasMore is
// true to walk past guarded/deferred seeds and drain the backlog without
// starving later Runs. Every guard is evaluated before any child row of a
// candidate Run is deleted; a guarded Run keeps its whole cluster
// (queue/attempts/cancels).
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
// pointers to it. No cascade is assumed anywhere. The caller already holds the
// shared stop epoch and every session/Run lock in global order, so this only
// re-checks under those locks and never acquires another lock.
func (e *lcEngine) pruneRunCluster(ctx context.Context, runID uuid.UUID, cutoff time.Time) (bool, PruneRunHistoryResult, error) {
	var out PruneRunHistoryResult
	run, err := e.getRun(ctx, runID, false)
	if errors.Is(err, ErrRunNotFound) {
		return false, out, nil
	}
	if err != nil {
		return false, out, err
	}
	if !TerminalRunStatus(run.Status) || !run.UpdatedAt.Before(cutoff) {
		return false, out, nil
	}
	// Re-evaluate guards with the pre-acquired session/Run locks held.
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

// PruneRunHistoryAllTenants runs one bounded retention sweep over every tenant
// the store knows (tenant catalog on PostgreSQL, initialized tenant files on
// SQLite). It is the production scheduler's entry point: for each tenant it
// repeats PruneRunHistory pages with an advancing cursor until HasMore is false
// or PruneRunHistoryMaxPages pages were processed, so a backlog drains in one
// sweep while a huge or guarded-heavy history stays bounded. A failure on one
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
	base := normalizePruneOptions(opts)
	var (
		total PruneRunHistoryResult
		errs  []error
	)
	for _, tenantID := range tenants {
		pageOpts := base
		pageOpts.Cursor = nil
		for page := 0; page < PruneRunHistoryMaxPages; page++ {
			res, err := s.PruneRunHistory(ctx, tenantID, pageOpts)
			if err != nil {
				errs = append(errs, fmt.Errorf("tenant %s: %w", tenantID, err))
				break
			}
			total.Runs += res.Runs
			total.Attempts += res.Attempts
			total.Cancels += res.Cancels
			total.StopBatches += res.StopBatches
			total.QueueRows += res.QueueRows
			total.Skipped += res.Skipped
			total.DeferredBatches += res.DeferredBatches
			if !res.HasMore {
				break
			}
			if res.NextCursor != nil {
				pageOpts.Cursor = res.NextCursor
				if page == PruneRunHistoryMaxPages-1 {
					total.Capped = true
					total.HasMore = true
				}
				continue
			}
			// HasMore without a seed cursor is the bounded empty-batch page
			// continuing: only keep looping when this page actually made
			// progress, otherwise fail closed instead of spinning.
			if res.Runs > 0 || res.StopBatches > 0 {
				if page == PruneRunHistoryMaxPages-1 {
					total.Capped = true
					total.HasMore = true
				}
				continue
			}
			total.Capped = true
			total.HasMore = true
			break
		}
	}
	return total, errors.Join(errs...)
}

// RunRunHistoryRetention is the production retention loop: one sweep at boot,
// then every interval until ctx is cancelled. Each sweep drains bounded pages
// per tenant until no more expired seeds remain or the page cap is reached.
// Housekeeping failures are logged and retried on the next tick; they never
// take the process down.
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
		if res.Runs > 0 || res.StopBatches > 0 || res.DeferredBatches > 0 || res.Capped {
			log.Info("run history retention pruned",
				"runs", res.Runs, "attempts", res.Attempts,
				"cancels", res.Cancels, "stop_batches", res.StopBatches,
				"queue_rows", res.QueueRows, "skipped", res.Skipped,
				"deferred_batches", res.DeferredBatches, "capped", res.Capped)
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
