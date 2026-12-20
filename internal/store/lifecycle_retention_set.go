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

func addRetentionRef(m map[uuid.UUID]map[uuid.UUID]struct{}, target, from uuid.UUID) {
	if m[target] == nil {
		m[target] = make(map[uuid.UUID]struct{})
	}
	m[target][from] = struct{}{}
}

// pruneRunHistory retires one bounded page of expired stop batches and expired
// terminal Runs as a coherent set. It takes the shared tenant stop epoch before
// any session/Run lock (BeginStop takes the exclusive epoch before locking
// sessions), then pre-locks the page's sessions and Runs in one globally
// ascending order. A stop-batch cluster reached from a seed Run is processed
// atomically with it, so the joint greatest-fixpoint over the paged prunable Run
// set never splits a cycle: overlapping batches, duplicate empty run-scoped
// batches and a batch whose own targets are parent/child all converge.
func (e *lcEngine) pruneRunHistory(ctx context.Context, opts PruneRunHistoryOptions) (PruneRunHistoryResult, error) {
	var out PruneRunHistoryResult
	now := e.now()
	cutoff := now.Add(-opts.Retention)
	replayCutoff := now.Add(-opts.StopReplayWindow)

	if _, err := e.lockEpochShared(ctx); err != nil {
		return out, err
	}

	batches := make(map[uuid.UUID]*retentionBatch)
	cancelStops := make(map[uuid.UUID]map[uuid.UUID]struct{})
	scopeStops := make(map[uuid.UUID]map[uuid.UUID]struct{})
	loadBatch := func(stopID uuid.UUID, scopeRunID *uuid.UUID, createdAt time.Time) (*retentionBatch, error) {
		if b, ok := batches[stopID]; ok {
			return b, nil
		}
		b := &retentionBatch{stopID: stopID, scopeRunID: scopeRunID, createdAt: createdAt}
		batches[stopID] = b
		if b.scopeRunID != nil {
			addRetentionRef(scopeStops, *b.scopeRunID, b.stopID)
		}
		qc := fmt.Sprintf(`SELECT run_id FROM run_cancels
			WHERE tenant_id = %s AND stop_id = %s ORDER BY run_id`, e.d.p(1), e.d.p(2))
		rows, err := e.tx.Query(ctx, qc, e.d.uuidArg(e.tenantID), e.d.uuidArg(stopID))
		if err != nil {
			return nil, fmt.Errorf("store: list stop batch targets for retention: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var rawRun any
			if err := rows.Scan(&rawRun); err != nil {
				return nil, err
			}
			runID, err := uuidFromAny(rawRun)
			if err != nil {
				return nil, err
			}
			b.targets = append(b.targets, runID)
			addRetentionRef(cancelStops, runID, stopID)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return b, nil
	}
	// Select one bounded page of expired terminal Runs. Stop batches that reach
	// this page are expanded as a cluster (all their target/scope Runs) so the
	// joint batch+lineage fixpoint below never splits a cycle across transactions.
	seedIDs := make([]uuid.UUID, 0, opts.BatchSize)
	qs := fmt.Sprintf(`SELECT run_id FROM runs
		WHERE tenant_id = %s AND status IN ('done', 'failed', 'canceled')
		  AND updated_at < %s
		ORDER BY updated_at, run_id LIMIT %d`,
		e.d.p(1), e.d.p(2), opts.BatchSize)
	rows, err := e.tx.Query(ctx, qs, e.d.uuidArg(e.tenantID), e.d.timeArg(cutoff))
	if err != nil {
		return out, fmt.Errorf("store: select retention candidates: %w", err)
	}
	for rows.Next() {
		var rawID any
		if err := rows.Scan(&rawID); err != nil {
			rows.Close()
			return out, err
		}
		id, err := uuidFromAny(rawID)
		if err != nil {
			rows.Close()
			return out, err
		}
		seedIDs = append(seedIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	lockSet := make(map[uuid.UUID]struct{}, len(seedIDs))
	queue := make([]uuid.UUID, 0, len(seedIDs))
	addRun := func(id uuid.UUID) {
		if id == uuid.Nil {
			return
		}
		if _, ok := lockSet[id]; ok {
			return
		}
		lockSet[id] = struct{}{}
		queue = append(queue, id)
	}
	for _, id := range seedIDs {
		addRun(id)
	}
	expandedBatches := make(map[uuid.UUID]bool)
	for len(queue) > 0 {
		runID := queue[0]
		queue = queue[1:]
		type batchHit struct {
			stopID     uuid.UUID
			scopeRunID *uuid.UUID
			createdAt  time.Time
		}
		qb := fmt.Sprintf(`SELECT b.stop_id, b.scope_run_id, b.created_at
			FROM stop_batches b
			WHERE b.tenant_id = %s AND (
			      b.scope_run_id = %s OR EXISTS (
			          SELECT 1 FROM run_cancels c
			           WHERE c.tenant_id = %s AND c.stop_id = b.stop_id AND c.run_id = %s))
			ORDER BY b.stop_id`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		rows, err = e.tx.Query(ctx, qb, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID),
			e.d.uuidArg(e.tenantID), e.d.uuidArg(runID))
		if err != nil {
			return out, fmt.Errorf("store: find stop batches reaching retention run: %w", err)
		}
		var hits []batchHit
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
			hit := batchHit{stopID: stopID, createdAt: e.scanTime(createdRaw)}
			if rawScope != nil {
				if sid, err := uuidFromAny(rawScope); err == nil && sid != uuid.Nil {
					hit.scopeRunID = &sid
				}
			}
			hits = append(hits, hit)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return out, err
		}
		rows.Close()
		for _, hit := range hits {
			if expandedBatches[hit.stopID] {
				continue
			}
			b, err := loadBatch(hit.stopID, hit.scopeRunID, hit.createdAt)
			if err != nil {
				return out, err
			}
			if !b.createdAt.Before(replayCutoff) {
				// Recent batches protect their Runs but need no cluster expansion:
				// their own targets cannot be pruned while they are retained.
				continue
			}
			expandedBatches[hit.stopID] = true
			if b.scopeRunID != nil {
				addRun(*b.scopeRunID)
			}
			for _, target := range b.targets {
				addRun(target)
			}
		}
	}
	// Empty old batches have no Run to reach through the candidate page; collect a
	// bounded page of them explicitly.
	qe := fmt.Sprintf(`SELECT stop_id, scope_run_id, created_at FROM stop_batches b
		WHERE b.tenant_id = %s AND b.created_at < %s AND b.scope_run_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM run_cancels c
		                   WHERE c.tenant_id = %s AND c.stop_id = b.stop_id)
		ORDER BY b.created_at, b.stop_id LIMIT %d`,
		e.d.p(1), e.d.p(2), e.d.p(3), opts.BatchSize)
	rows, err = e.tx.Query(ctx, qe, e.d.uuidArg(e.tenantID), e.d.timeArg(replayCutoff),
		e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: list empty stop batches for retention: %w", err)
	}
	type emptyHit struct {
		stopID     uuid.UUID
		scopeRunID *uuid.UUID
		createdAt  time.Time
	}
	var emptyHits []emptyHit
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
		hit := emptyHit{stopID: stopID, createdAt: e.scanTime(createdRaw)}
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
	for _, hit := range emptyHits {
		if _, err := loadBatch(hit.stopID, hit.scopeRunID, hit.createdAt); err != nil {
			return out, err
		}
		expandedBatches[hit.stopID] = true
	}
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
		for stopID := range cancelStops[runID] {
			if !retiring[stopID] {
				return true
			}
		}
		for stopID := range scopeStops[runID] {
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

	retiring := make(map[uuid.UUID]bool)
	for stopID := range expandedBatches {
		retiring[stopID] = true
	}
	// Empty batches have no Run to reach through the candidate page, so collect
	// them explicitly; BatchSize bounds how many stop batches one pass retires.
	emptyIDs := make([]uuid.UUID, 0)
	for stopID, b := range batches {
		if b.createdAt.Before(replayCutoff) && b.scopeRunID == nil && len(b.targets) == 0 {
			emptyIDs = append(emptyIDs, stopID)
		}
	}
	sort.Slice(emptyIDs, func(i, j int) bool {
		a, b := batches[emptyIDs[i]], batches[emptyIDs[j]]
		if !a.createdAt.Equal(b.createdAt) {
			return a.createdAt.Before(b.createdAt)
		}
		return emptyIDs[i].String() < emptyIDs[j].String()
	})
	if len(emptyIDs) > opts.BatchSize {
		emptyIDs = emptyIDs[:opts.BatchSize]
	}
	for _, stopID := range emptyIDs {
		retiring[stopID] = true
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

	// 2. Prune the locked terminal candidates leaf-first. The session and Run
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
