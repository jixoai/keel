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

// pruneRunHistory retires expired stop batches and expired terminal Runs as a
// coherent set. It takes the shared tenant stop epoch before any session/Run
// lock (BeginStop takes the exclusive epoch before locking sessions), then
// pre-locks every referenced session and Run in one globally ascending order.
// Expired batches are selected by a greatest-fixpoint over the prunable Run
// set so references originating only from the retiring batch/Run set never
// form a retention cycle: overlapping batches, duplicate empty run-scoped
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
	q := fmt.Sprintf(`SELECT stop_id, scope_run_id, created_at FROM stop_batches
		WHERE tenant_id = %s ORDER BY stop_id`, e.d.p(1))
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: list stop batches for retention: %w", err)
	}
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
		b := &retentionBatch{stopID: stopID, createdAt: e.scanTime(createdRaw)}
		if rawScope != nil {
			if sid, err := uuidFromAny(rawScope); err == nil && sid != uuid.Nil {
				b.scopeRunID = &sid
			}
		}
		batches[stopID] = b
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	cancelStops := make(map[uuid.UUID]map[uuid.UUID]struct{})
	scopeStops := make(map[uuid.UUID]map[uuid.UUID]struct{})
	for _, b := range batches {
		if b.scopeRunID != nil {
			addRetentionRef(scopeStops, *b.scopeRunID, b.stopID)
		}
	}
	qc := fmt.Sprintf(`SELECT stop_id, run_id FROM run_cancels
		WHERE tenant_id = %s ORDER BY stop_id, run_id`, e.d.p(1))
	rows, err = e.tx.Query(ctx, qc, e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: list run cancels for retention: %w", err)
	}
	for rows.Next() {
		var rawStop, rawRun any
		if err := rows.Scan(&rawStop, &rawRun); err != nil {
			rows.Close()
			return out, err
		}
		stopID, err := uuidFromAny(rawStop)
		if err != nil {
			rows.Close()
			return out, err
		}
		runID, err := uuidFromAny(rawRun)
		if err != nil {
			rows.Close()
			return out, err
		}
		addRetentionRef(cancelStops, runID, stopID)
		if b, ok := batches[stopID]; ok {
			b.targets = append(b.targets, runID)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	// Collect every Run needed by this pass: all batch targets/scopes and all
	// currently expired terminal Runs. They are locked once, in global session
	// then Run order, before any decision or delete.
	lockSet := make(map[uuid.UUID]struct{})
	for _, b := range batches {
		if b.scopeRunID != nil {
			lockSet[*b.scopeRunID] = struct{}{}
		}
		for _, rid := range b.targets {
			lockSet[rid] = struct{}{}
		}
	}
	qs := fmt.Sprintf(`SELECT run_id, status, updated_at FROM runs WHERE tenant_id = %s`, e.d.p(1))
	rows, err = e.tx.Query(ctx, qs, e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: snapshot retention runs: %w", err)
	}
	for rows.Next() {
		var (
			rawID, rawAt any
			status       string
		)
		if err := rows.Scan(&rawID, &status, &rawAt); err != nil {
			rows.Close()
			return out, err
		}
		id, err := uuidFromAny(rawID)
		if err != nil {
			rows.Close()
			return out, err
		}
		if TerminalRunStatus(status) && e.scanTime(rawAt).Before(cutoff) {
			lockSet[id] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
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
	ql := fmt.Sprintf(`SELECT run_id, parent_run_id, root_run_id FROM runs WHERE tenant_id = %s`, e.d.p(1))
	rows, err = e.tx.Query(ctx, ql, e.d.uuidArg(e.tenantID))
	if err != nil {
		return out, fmt.Errorf("store: load retention lineage: %w", err)
	}
	for rows.Next() {
		var rawID, rawParent, rawRoot any
		if err := rows.Scan(&rawID, &rawParent, &rawRoot); err != nil {
			rows.Close()
			return out, err
		}
		id, err := uuidFromAny(rawID)
		if err != nil {
			rows.Close()
			return out, err
		}
		var targets []uuid.UUID
		addTarget := func(raw any) error {
			if raw == nil {
				return nil
			}
			target, err := uuidFromAny(raw)
			if err != nil {
				return err
			}
			if target == uuid.Nil || target == id {
				return nil
			}
			for _, seen := range targets {
				if seen == target {
					return nil
				}
			}
			targets = append(targets, target)
			addRetentionRef(referrers, target, id)
			return nil
		}
		if err := addTarget(rawParent); err != nil {
			rows.Close()
			return out, err
		}
		if err := addTarget(rawRoot); err != nil {
			rows.Close()
			return out, err
		}
		if len(targets) > 0 {
			referencedBy[id] = targets
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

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
	for id, b := range batches {
		if b.createdAt.Before(replayCutoff) {
			retiring[id] = true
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
