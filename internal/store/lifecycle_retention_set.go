package store

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

type retentionBatch struct {
	stopID     uuid.UUID
	scopeRunID *uuid.UUID
	createdAt  time.Time
	targets    []uuid.UUID
}

type retentionCandidate struct {
	runID uuid.UUID
	at    time.Time
}

type retentionBatchHit struct {
	stopID     uuid.UUID
	scopeRunID *uuid.UUID
	createdAt  time.Time
}

func addRetentionRef(m map[uuid.UUID]map[uuid.UUID]struct{}, target, from uuid.UUID) {
	if m[target] == nil {
		m[target] = make(map[uuid.UUID]struct{})
	}
	m[target][from] = struct{}{}
}

// pruneRunHistory retires one bounded page of expired stop batches and expired
// terminal Runs as a coherent set. It takes the shared tenant stop epoch before
// any session/Run lock (BeginStop takes the exclusive epoch before locking
// sessions), then pre-locks at most BatchSize Runs in one globally ascending
// order. A bounded keyset cursor over (updated_at, run_id) lets production
// sweeps advance past guarded/deferred seeds instead of pinning on the oldest
// page.
//
// A stop-batch cluster reached from a seed Run is processed atomically with it,
// so the joint greatest-fixpoint over the paged prunable Run set never splits a
// cycle: overlapping batches, duplicate empty run-scoped batches and a batch
// whose own targets are parent/child all converge. Cluster expansion is
// charged against the same BatchSize budget as the seed page: an old batch (or
// connected old-batch cluster) whose Runs do not fit the remaining budget is
// deferred (reported in DeferredBatches) without mutating it; the "load"
// query reads at most BatchSize+1 target rows to detect an oversized batch.
func (e *lcEngine) pruneRunHistory(ctx context.Context, opts PruneRunHistoryOptions) (PruneRunHistoryResult, error) {
	var out PruneRunHistoryResult
	now := e.now()
	cutoff := now.Add(-opts.Retention)
	replayCutoff := now.Add(-opts.StopReplayWindow)

	if _, err := e.lockEpochShared(ctx); err != nil {
		return out, err
	}

	// Select one keyset page of expired terminal seed Runs. The extra lookahead
	// row is neither locked nor pruned; it only makes HasMore exact.
	type seedRow struct {
		runID     uuid.UUID
		updatedAt time.Time
	}
	seedArgs := []any{e.d.uuidArg(e.tenantID), e.d.timeArg(cutoff)}
	cursorPred := ""
	if opts.Cursor != nil {
		seedArgs = append(seedArgs, e.d.timeArg(opts.Cursor.UpdatedAt),
			e.d.timeArg(opts.Cursor.UpdatedAt), e.d.uuidArg(opts.Cursor.RunID))
		cursorPred = fmt.Sprintf(` AND (updated_at > %s OR (updated_at = %s AND run_id > %s))`,
			e.d.p(3), e.d.p(4), e.d.p(5))
	}
	qs := fmt.Sprintf(`SELECT updated_at, run_id FROM runs
		WHERE tenant_id = %s AND status IN ('done', 'failed', 'canceled')
		  AND updated_at < %s%s
		ORDER BY updated_at, run_id LIMIT %d`,
		e.d.p(1), e.d.p(2), cursorPred, opts.BatchSize+1)
	rows, err := e.tx.Query(ctx, qs, seedArgs...)
	if err != nil {
		return out, fmt.Errorf("store: select retention seed page: %w", err)
	}
	var seeds []seedRow
	for rows.Next() {
		var updatedRaw, rawID any
		if err := rows.Scan(&updatedRaw, &rawID); err != nil {
			rows.Close()
			return out, err
		}
		id, err := uuidFromAny(rawID)
		if err != nil {
			rows.Close()
			return out, err
		}
		seeds = append(seeds, seedRow{runID: id, updatedAt: e.scanTime(updatedRaw)})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	lookaheadMore := false
	if len(seeds) > opts.BatchSize {
		lookaheadMore = true
		seeds = seeds[:opts.BatchSize]
	}

	batches := make(map[uuid.UUID]*retentionBatch)
	expandedBatches := make(map[uuid.UUID]bool)
	deferredBatches := make(map[uuid.UUID]bool)
	lockSet := make(map[uuid.UUID]struct{}, opts.BatchSize)

	// loadOldBatch reads one old batch's targets with at most BatchSize+1 rows.
	// truncated=true means the batch alone has more targets than any single
	// transaction may lock; it is deferred and never partially expanded.
	loadOldBatch := func(hit retentionBatchHit) (*retentionBatch, bool, error) {
		if b, ok := batches[hit.stopID]; ok {
			return b, false, nil
		}
		b := &retentionBatch{stopID: hit.stopID, scopeRunID: hit.scopeRunID, createdAt: hit.createdAt}
		qc := fmt.Sprintf(`SELECT run_id FROM run_cancels
			WHERE tenant_id = %s AND stop_id = %s ORDER BY run_id LIMIT %d`,
			e.d.p(1), e.d.p(2), opts.BatchSize+1)
		rows, err := e.tx.Query(ctx, qc, e.d.uuidArg(e.tenantID), e.d.uuidArg(hit.stopID))
		if err != nil {
			return nil, false, fmt.Errorf("store: list stop batch targets for retention: %w", err)
		}
		for rows.Next() {
			var rawRun any
			if err := rows.Scan(&rawRun); err != nil {
				rows.Close()
				return nil, false, err
			}
			runID, err := uuidFromAny(rawRun)
			if err != nil {
				rows.Close()
				return nil, false, err
			}
			b.targets = append(b.targets, runID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, false, err
		}
		rows.Close()
		if len(b.targets) > opts.BatchSize {
			return nil, true, nil
		}
		batches[hit.stopID] = b
		return b, false, nil
	}

	findHits := func(runID uuid.UUID) ([]retentionBatchHit, error) {
		qb := fmt.Sprintf(`SELECT b.stop_id, b.scope_run_id, b.created_at
			FROM stop_batches b
			WHERE b.tenant_id = %s AND (
			      b.scope_run_id = %s OR EXISTS (
			          SELECT 1 FROM run_cancels c
			           WHERE c.tenant_id = %s AND c.stop_id = b.stop_id AND c.run_id = %s))
			ORDER BY b.stop_id`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		rows, err := e.tx.Query(ctx, qb, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
			e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
		if err != nil {
			return nil, fmt.Errorf("store: find stop batches reaching retention run: %w", err)
		}
		var hits []retentionBatchHit
		for rows.Next() {
			var rawStop, rawScope, createdRaw any
			if err := rows.Scan(&rawStop, &rawScope, &createdRaw); err != nil {
				rows.Close()
				return nil, err
			}
			stopID, err := uuidFromAny(rawStop)
			if err != nil {
				rows.Close()
				return nil, err
			}
			hit := retentionBatchHit{stopID: stopID, createdAt: e.scanTime(createdRaw)}
			if rawScope != nil {
				if sid, err := uuidFromAny(rawScope); err == nil && sid != uuid.Nil {
					hit.scopeRunID = &sid
				}
			}
			hits = append(hits, hit)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		return hits, nil
	}

	// processSeed expands the old stop-batch clusters reachable from one seed
	// Run within the remaining Run budget. When earlier seeds of the page
	// consumed the budget this seed is left for the next page (returns false so
	// the cursor stays before it), so the cursor never advances past
	// uninspected Runs. An old batch (or connected old-batch cluster) larger
	// than BatchSize is deferred instead: the batch is retained, the seed is
	// locked and guarded by it through the DB reference check, and the cursor
	// advances.
	processSeed := func(seedID uuid.UUID) (bool, error) {
		if _, ok := lockSet[seedID]; ok {
			return true, nil
		}
		if len(lockSet) >= opts.BatchSize {
			return false, nil
		}
		tentative := map[uuid.UUID]struct{}{seedID: {}}
		queue := []uuid.UUID{seedID}
		tentativeExpanded := make(map[uuid.UUID]bool)
		tentativeDeferred := make(map[uuid.UUID]bool)
		unionSize := func(scope *uuid.UUID, targets []uuid.UUID) int {
			extra := make(map[uuid.UUID]struct{}, len(targets)+1)
			if scope != nil && *scope != uuid.Nil {
				if _, ok := lockSet[*scope]; !ok {
					if _, ok := tentative[*scope]; !ok {
						extra[*scope] = struct{}{}
					}
				}
			}
			for _, target := range targets {
				if target == uuid.Nil {
					continue
				}
				if _, ok := lockSet[target]; !ok {
					if _, ok := tentative[target]; !ok {
						extra[target] = struct{}{}
					}
				}
			}
			return len(lockSet) + len(tentative) + len(extra)
		}
		deferOversized := func(stopID uuid.UUID) (bool, error) {
			for sid := range tentativeExpanded {
				deferredBatches[sid] = true
			}
			for sid := range tentativeDeferred {
				deferredBatches[sid] = true
			}
			deferredBatches[stopID] = true
			// Keep only the seed itself: its retained-batch DB guard prevents
			// pruning, and dropping the tentative expansion keeps the Runs
			// untouched and the lock budget bounded.
			lockSet[seedID] = struct{}{}
			return true, nil
		}
		for len(queue) > 0 {
			runID := queue[0]
			queue = queue[1:]
			hits, err := findHits(runID)
			if err != nil {
				return false, err
			}
			for _, hit := range hits {
				if !hit.createdAt.Before(replayCutoff) {
					// Recent batches protect their Runs with no cluster expansion:
					// their own targets cannot be pruned while they are retained.
					continue
				}
				if expandedBatches[hit.stopID] || tentativeExpanded[hit.stopID] ||
					deferredBatches[hit.stopID] || tentativeDeferred[hit.stopID] {
					continue
				}
				b, truncated, err := loadOldBatch(hit)
				if err != nil {
					return false, err
				}
				if truncated {
					tentativeDeferred[hit.stopID] = true
					continue
				}
				if unionSize(b.scopeRunID, b.targets) > opts.BatchSize {
					if len(lockSet) == 0 {
						// Even with a fresh page the connected cluster does not
						// fit: defer it rather than partially lock/prune it.
						return deferOversized(hit.stopID)
					}
					// Earlier seeds consumed the budget; stop before this seed
					// so the next page gives its cluster a fresh budget.
					return false, nil
				}
				tentativeExpanded[hit.stopID] = true
				if b.scopeRunID != nil && *b.scopeRunID != uuid.Nil {
					if _, ok := lockSet[*b.scopeRunID]; !ok {
						if _, ok := tentative[*b.scopeRunID]; !ok {
							tentative[*b.scopeRunID] = struct{}{}
							queue = append(queue, *b.scopeRunID)
						}
					}
				}
				for _, target := range b.targets {
					if _, ok := lockSet[target]; !ok {
						if _, ok := tentative[target]; !ok {
							tentative[target] = struct{}{}
							queue = append(queue, target)
						}
					}
				}
			}
		}
		for id := range tentative {
			lockSet[id] = struct{}{}
		}
		for stopID := range tentativeExpanded {
			expandedBatches[stopID] = true
		}
		for stopID := range tentativeDeferred {
			deferredBatches[stopID] = true
		}
		return true, nil
	}

	processed := 0
	var lastCursor *PruneRunHistoryCursor
	for _, seed := range seeds {
		advanced, err := processSeed(seed.runID)
		if err != nil {
			return out, err
		}
		if !advanced {
			break
		}
		processed++
		lastCursor = &PruneRunHistoryCursor{UpdatedAt: seed.updatedAt, RunID: seed.runID}
	}

	// Empty old session/tenant batches have no Run to reach through the seed
	// page; collect a bounded page of them explicitly.
	qe := fmt.Sprintf(`SELECT stop_id, scope_run_id, created_at FROM stop_batches b
		WHERE b.tenant_id = %s AND b.created_at < %s AND b.scope_run_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM run_cancels c
		                   WHERE c.tenant_id = %s AND c.stop_id = b.stop_id)
		ORDER BY b.created_at, b.stop_id LIMIT %d`,
		e.d.p(1), e.d.p(2), e.d.p(3), opts.BatchSize+1)
	rows, err = e.tx.Query(ctx, qe, e.d.uuidArg(e.tenantID), e.d.timeArg(replayCutoff),
		e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: list empty stop batches for retention: %w", err)
	}
	var emptyHits []retentionBatchHit
	for rows.Next() {
		var rawStop, rawScope, createdRaw any
		if err := rows.Scan(&rawStop, &rawScope, &createdRaw); err != nil {
			rows.Close()
			return out, err
		}
		stopID, err := uuidFromAny(rawStop)
		if err != nil {
			rows.Close()
			return out, err
		}
		hit := retentionBatchHit{stopID: stopID, createdAt: e.scanTime(createdRaw)}
		if rawScope != nil {
			if sid, err := uuidFromAny(rawScope); err == nil && sid != uuid.Nil {
				hit.scopeRunID = &sid
			}
		}
		emptyHits = append(emptyHits, hit)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	emptyMore := len(emptyHits) > opts.BatchSize
	if emptyMore {
		emptyHits = emptyHits[:opts.BatchSize]
	}
	for _, hit := range emptyHits {
		if _, ok := batches[hit.stopID]; !ok {
			if _, truncated, err := loadOldBatch(hit); err != nil {
				return out, err
			} else if truncated {
				deferredBatches[hit.stopID] = true
				continue
			}
		}
		expandedBatches[hit.stopID] = true
	}
	out.NextCursor = lastCursor
	out.HasMore = lookaheadMore || processed < len(seeds) || emptyMore
	out.DeferredBatches = int64(len(deferredBatches))

	lockIDs := make([]uuid.UUID, 0, len(lockSet))
	for id := range lockSet {
		lockIDs = append(lockIDs, id)
	}
	sort.Slice(lockIDs, func(i, j int) bool { return lockIDs[i].String() < lockIDs[j].String() })
	locked, err := e.lockRunsForRetention(ctx, lockIDs)
	if err != nil {
		return out, err
	}

	var candidates []retentionCandidate
	for id, run := range locked {
		if TerminalRunStatus(run.Status) && run.UpdatedAt.Before(cutoff) {
			candidates = append(candidates, retentionCandidate{runID: id, at: run.UpdatedAt})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].at.Equal(candidates[j].at) {
			return candidates[i].at.Before(candidates[j].at)
		}
		return candidates[i].runID.String() < candidates[j].runID.String()
	})

	// Load every retained/deferred batch reference for each candidate directly
	// from the database. This keeps guards exact even when a batch was deferred
	// before all its targets could be inspected.
	runStops := make(map[uuid.UUID][]uuid.UUID, len(candidates))
	for _, candidate := range candidates {
		qrefs := fmt.Sprintf(`SELECT stop_id FROM run_cancels
			WHERE tenant_id = %s AND run_id = %s
			UNION
			SELECT stop_id FROM stop_batches
			WHERE tenant_id = %s AND scope_run_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		rows, err := e.tx.Query(ctx, qrefs, e.d.uuidArg(e.tenantID), e.d.uuidArg(candidate.runID),
			e.d.uuidArg(e.tenantID), e.d.uuidArg(candidate.runID))
		if err != nil {
			return out, fmt.Errorf("store: load retention batch refs: %w", err)
		}
		var stops []uuid.UUID
		for rows.Next() {
			var rawStop any
			if err := rows.Scan(&rawStop); err != nil {
				rows.Close()
				return out, err
			}
			stopID, err := uuidFromAny(rawStop)
			if err != nil {
				rows.Close()
				return out, err
			}
			stops = append(stops, stopID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return out, err
		}
		rows.Close()
		runStops[candidate.runID] = stops
	}

	referrers := make(map[uuid.UUID]map[uuid.UUID]struct{})
	referencedBy := make(map[uuid.UUID][]uuid.UUID)
	for id, run := range locked {
		var targets []uuid.UUID
		addTarget := func(target *uuid.UUID) {
			if target == nil || *target == uuid.Nil || *target == id {
				return
			}
			for _, seen := range targets {
				if seen == *target {
					return
				}
			}
			targets = append(targets, *target)
		}
		addTarget(run.ParentRunID)
		if run.RootRunID != uuid.Nil {
			addTarget(&run.RootRunID)
		}
		if len(targets) > 0 {
			referencedBy[id] = targets
		}
	}
	// Only the selected candidates' direct referrers are needed: a referrer
	// outside the paged candidate set is never prunable in this pass, so it
	// blocks its target without any propagation of its own.
	ql := fmt.Sprintf(`SELECT run_id FROM runs
		WHERE tenant_id = %s AND run_id <> %s
		  AND (parent_run_id = %s OR root_run_id = %s)`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	for _, candidate := range candidates {
		rows, err = e.tx.Query(ctx, ql, e.d.uuidArg(e.tenantID), e.d.uuidArg(candidate.runID),
			e.d.uuidArg(candidate.runID), e.d.uuidArg(candidate.runID))
		if err != nil {
			return out, fmt.Errorf("store: load retention lineage referrers: %w", err)
		}
		for rows.Next() {
			var rawID any
			if err := rows.Scan(&rawID); err != nil {
				rows.Close()
				return out, err
			}
			referrer, err := uuidFromAny(rawID)
			if err != nil {
				rows.Close()
				return out, err
			}
			addRetentionRef(referrers, candidate.runID, referrer)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return out, err
		}
		rows.Close()
	}

	batchGuarded := func(runID uuid.UUID, retiring map[uuid.UUID]bool) bool {
		for _, stopID := range runStops[runID] {
			if !retiring[stopID] {
				return true
			}
		}
		return false
	}
	prunableRuns := func(retiring map[uuid.UUID]bool) map[uuid.UUID]bool {
		prunable := make(map[uuid.UUID]bool, len(candidates))
		for _, c := range candidates {
			prunable[c.runID] = true
		}
		queue := make([]uuid.UUID, 0)
		remove := func(id uuid.UUID) {
			if prunable[id] {
				delete(prunable, id)
				queue = append(queue, id)
			}
		}
		for id := range prunable {
			if batchGuarded(id, retiring) {
				remove(id)
			}
		}
		for id := range prunable {
			for ref := range referrers[id] {
				if !prunable[ref] {
					remove(id)
					break
				}
			}
		}
		for len(queue) > 0 {
			removed := queue[0]
			queue = queue[1:]
			for _, target := range referencedBy[removed] {
				remove(target)
			}
		}
		return prunable
	}

	retiring := make(map[uuid.UUID]bool, len(expandedBatches))
	for stopID := range expandedBatches {
		if _, ok := batches[stopID]; ok {
			retiring[stopID] = true
		}
	}
	for {
		prunable := prunableRuns(retiring)
		next := make(map[uuid.UUID]bool, len(retiring))
		for stopID := range retiring {
			b := batches[stopID]
			eligible := true
			if b.scopeRunID != nil {
				if _, exists := locked[*b.scopeRunID]; exists && !prunable[*b.scopeRunID] {
					eligible = false
				}
			}
			if eligible {
				for _, rid := range b.targets {
					if _, exists := locked[rid]; exists && !prunable[rid] {
						eligible = false
						break
					}
				}
			}
			if eligible {
				next[stopID] = true
			}
		}
		if len(next) == len(retiring) {
			retiring = next
			break
		}
		retiring = next
	}

	stopIDs := make([]uuid.UUID, 0, len(retiring))
	for stopID := range retiring {
		stopIDs = append(stopIDs, stopID)
	}
	sort.Slice(stopIDs, func(i, j int) bool { return stopIDs[i].String() < stopIDs[j].String() })
	for _, stopID := range stopIDs {
		dc := fmt.Sprintf(`DELETE FROM run_cancels WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2))
		tag, err := e.tx.Exec(ctx, dc, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID))
		if err != nil {
			return out, fmt.Errorf("store: delete expired run cancels: %w", err)
		}
		out.Cancels += tag.RowsAffected()
		db := fmt.Sprintf(`DELETE FROM stop_batches WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2))
		tag, err = e.tx.Exec(ctx, db, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID))
		if err != nil {
			return out, fmt.Errorf("store: delete expired stop batch: %w", err)
		}
		out.StopBatches += tag.RowsAffected()
	}

	// Prune the locked terminal candidates leaf-first. The session and Run
	// locks were all acquired above in global order, so pruning never takes a
	// new lock and a concurrent RequeueRun either committed first (excluded
	// from candidates) or waits for this transaction.
	for pass := 0; pass < 64; pass++ {
		progress := false
		for _, cand := range candidates {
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
		if !progress {
			break
		}
	}
	return out, nil
}
