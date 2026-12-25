package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func lcTouchRun(t *testing.T, st *Store, tenant, runID uuid.UUID, at time.Time) {
	t.Helper()
	lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
		q := fmt.Sprintf(`UPDATE runs SET updated_at = %s WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		_, err := e.tx.Exec(ctx, q, e.d.timeArg(at), e.d.uuidArg(tenant), e.d.uuidArg(runID))
		return err
	})
}

func lcTouchBatch(t *testing.T, st *Store, tenant, stopID uuid.UUID, at time.Time) {
	t.Helper()
	lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
		q := fmt.Sprintf(`UPDATE stop_batches SET created_at = %s WHERE tenant_id = %s AND stop_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		_, err := e.tx.Exec(ctx, q, e.d.timeArg(at), e.d.uuidArg(tenant), e.d.uuidArg(stopID))
		return err
	})
}

func lcCount(t *testing.T, st *Store, tenant uuid.UUID, query string) int64 {
	t.Helper()
	return lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
		return strings.ReplaceAll(query, "$1", e.d.p(1)), []any{e.d.uuidArg(tenant)}
	})
}

func TestLifecycleRetentionGuardsAndFKOrder(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			recent := time.Now().UTC()

			// A non-terminal old run is never pruned; a top-level terminal self-root
			// is prunable once old enough.
			tenant := lcTenant(t, st)
			liveSession, liveCard := lcSessionWithCard(t, st, tenant)
			liveRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: liveSession, TaskID: liveCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			lcTouchRun(t, st, tenant, liveRun.Run.RunID, old)
			topSession, topCard := lcSessionWithCard(t, st, tenant)
			topRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: topSession, TaskID: topCard.TaskID})
			lcSetRun(t, st, tenant, topRun.Run.RunID, RunStatusDone, 0, &old)
			topAttempt := uuid.New()
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: topAttempt, RunID: topRun.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: time.Hour})
			if err != nil {
				t.Fatalf("prune nonterminal/top-level: %v", err)
			}
			if res.Runs != 1 || res.Attempts != 1 {
				t.Fatalf("prune result = %+v, want 1 run / 1 attempt", res)
			}
			if row, err := st.GetRunRecord(ctx, tenant, liveRun.Run.RunID); err != nil || row.Status != RunStatusPending {
				t.Fatalf("non-terminal old run pruned: %+v err=%v", row, err)
			}
			if _, err := st.GetRunRecord(ctx, tenant, topRun.Run.RunID); err == nil {
				t.Fatal("old top-level terminal self-root run survived prune")
			}

			// FK order + cluster counts: a stopped pending head with a queued
			// successor has run_cancels, an attempt, and a queue row. Directly
			// deleting either run fails on its children; prune deletes in FK order.
			clusterTenant := lcTenant(t, st)
			clusterSession, clusterCard := lcSessionWithCard(t, st, clusterTenant)
			head, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: clusterTenant, SessionID: clusterSession, TaskID: clusterCard.TaskID})
			succ, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: clusterTenant, SessionID: clusterSession, TaskID: clusterCard.TaskID})
			lcInsertAttempt(t, st, clusterTenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: head.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: clusterTenant, RequestID: "retention-cluster",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &clusterSession},
			})
			if err != nil || len(stopRes.Targets) != 2 {
				t.Fatalf("stop cluster = %+v err=%v", stopRes, err)
			}
			for _, rid := range []uuid.UUID{head.Run.RunID, succ.Run.RunID} {
				if err := lcExecErr(t, st, clusterTenant, func(ctx context.Context, e *lcEngine) error {
					q := fmt.Sprintf(`DELETE FROM runs WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
					_, err := e.tx.Exec(ctx, q, e.d.uuidArg(clusterTenant), e.d.uuidArg(rid))
					return err
				}); err == nil {
					t.Fatalf("direct DELETE of run %s with children succeeded (FK order not enforced)", rid)
				}
			}
			lcTouchRun(t, st, clusterTenant, head.Run.RunID, old)
			lcTouchRun(t, st, clusterTenant, succ.Run.RunID, old)
			lcTouchBatch(t, st, clusterTenant, stopRes.StopID, old)
			lcExec(t, st, clusterTenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET head_run_id = %s, last_run_id = %s WHERE tenant_id = %s AND session_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
				_, err := e.tx.Exec(ctx, q,
					e.d.uuidArg(head.Run.RunID), e.d.uuidArg(succ.Run.RunID),
					e.d.uuidArg(clusterTenant), e.d.uuidArg(clusterSession))
				return err
			})
			res, err = st.PruneRunHistory(ctx, clusterTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune cluster: %v", err)
			}
			if res.Runs != 2 || res.Attempts != 1 || res.QueueRows != 1 || res.Cancels != 2 || res.StopBatches != 1 {
				t.Fatalf("cluster prune result = %+v, want 2 runs, 1 attempt, 1 queue, 2 cancels, 1 batch", res)
			}
			for _, table := range []string{"runs", "run_attempts", "session_run_queue", "run_cancels", "stop_batches"} {
				if n := lcCount(t, st, clusterTenant,
					`SELECT count(*) FROM `+table+` WHERE tenant_id = $1`); n != 0 {
					t.Fatalf("%s rows after prune = %d, want 0", table, n)
				}
			}
			state, err := st.GetSessionRunState(ctx, clusterTenant, clusterSession)
			if err != nil {
				t.Fatalf("session state after prune: %v", err)
			}
			if state.HeadRunID != nil || state.LastRunID != nil {
				t.Fatalf("dangling session pointers after prune: %+v", state)
			}

			// Root reference guard: an old terminal parent with a recent child is
			// skipped whole-cluster (its attempt survives). Once the child is old
			// too, leaf-first pruning removes both.
			guardTenant := lcTenant(t, st)
			pSession, pCard := lcSessionWithCard(t, st, guardTenant)
			cSession, cCard := lcSessionWithCard(t, st, guardTenant)
			parent, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: guardTenant, SessionID: pSession, TaskID: pCard.TaskID})
			child, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: guardTenant, SessionID: cSession, TaskID: cCard.TaskID,
				ParentRunID: &parent.Run.RunID, RootRunID: &parent.Run.RunID,
			})
			if err != nil {
				t.Fatalf("create child run: %v", err)
			}
			lcSetRun(t, st, guardTenant, parent.Run.RunID, RunStatusDone, 0, &old)
			lcSetRun(t, st, guardTenant, child.Run.RunID, RunStatusDone, 0, &recent)
			parentAttempt := uuid.New()
			lcInsertAttempt(t, st, guardTenant, RunAttemptRecord{
				AttemptID: parentAttempt, RunID: parent.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			res, err = st.PruneRunHistory(ctx, guardTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune guarded parent: %v", err)
			}
			if res.Runs != 0 || res.Skipped == 0 {
				t.Fatalf("guarded prune = %+v, want skipped parent", res)
			}
			if row, err := st.GetRunRecord(ctx, guardTenant, parent.Run.RunID); err != nil || row.Status != RunStatusDone {
				t.Fatalf("guarded parent = %+v err=%v", row, err)
			}
			if n := lcScalarInt(t, st, guardTenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM run_attempts WHERE tenant_id = %s AND attempt_id = %s`, e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(guardTenant), e.d.uuidArg(parentAttempt)}
			}); n != 1 {
				t.Fatalf("guarded parent attempt rows = %d, want 1 (not partially deleted)", n)
			}
			lcTouchRun(t, st, guardTenant, child.Run.RunID, old)
			res, err = st.PruneRunHistory(ctx, guardTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune parent+child: %v", err)
			}
			if res.Runs != 2 || res.Attempts != 1 {
				t.Fatalf("leaf-first prune result = %+v, want 2 runs / 1 attempt", res)
			}

			// A retained (recent) stop batch protects its old terminal target
			// through run_cancels and its scope_run_id; after the batch's window
			// expires both the batch and the run prune.
			batchTenant := lcTenant(t, st)
			bSession, bCard := lcSessionWithCard(t, st, batchTenant)
			bRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: batchTenant, SessionID: bSession, TaskID: bCard.TaskID})
			bStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: batchTenant, RequestID: "retention-batch",
				Scope: StopScope{Kind: StopScopeRun, RunID: &bRun.Run.RunID},
			})
			if err != nil || bStop.Epoch != 1 {
				t.Fatalf("stop batch setup = %+v err=%v", bStop, err)
			}
			lcTouchRun(t, st, batchTenant, bRun.Run.RunID, old)
			res, err = st.PruneRunHistory(ctx, batchTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune with retained batch: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 {
				t.Fatalf("retained batch prune = %+v, want target and batch kept", res)
			}
			if _, err := st.GetRunRecord(ctx, batchTenant, bRun.Run.RunID); err != nil {
				t.Fatalf("old target run deleted while batch retained: %v", err)
			}
			if batch, found, err := st.GetStopBatch(ctx, batchTenant, "retention-batch"); err != nil || !found || batch.StopID != bStop.StopID {
				t.Fatalf("retained batch = %+v found=%v err=%v", batch, found, err)
			}
			lcTouchBatch(t, st, batchTenant, bStop.StopID, old)
			res, err = st.PruneRunHistory(ctx, batchTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune after batch window: %v", err)
			}
			if res.Runs != 1 || res.Cancels != 1 || res.StopBatches != 1 {
				t.Fatalf("expired batch prune = %+v, want 1 run / 1 cancel / 1 batch", res)
			}
			if _, found, _ := st.GetStopBatch(ctx, batchTenant, "retention-batch"); found {
				t.Fatal("expired stop batch survived prune")
			}

			// Empty batch replay window keeps at least max(StopReplayWindow, 24h).
			emptyTenant := lcTenant(t, st)
			emptySession := lcSession(t, st, emptyTenant)
			emptyStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: emptyTenant, RequestID: "empty-batch",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &emptySession},
			})
			if err != nil || len(emptyStop.Targets) != 0 {
				t.Fatalf("empty stop = %+v err=%v", emptyStop, err)
			}
			lcTouchBatch(t, st, emptyTenant, emptyStop.StopID, time.Now().UTC().Add(-23*time.Hour))
			if _, err := st.PruneRunHistory(ctx, emptyTenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, StopReplayWindow: time.Hour,
			}); err != nil {
				t.Fatalf("prune empty recent batch: %v", err)
			}
			if _, found, _ := st.GetStopBatch(ctx, emptyTenant, "empty-batch"); !found {
				t.Fatal("empty batch inside the 24h replay window was deleted")
			}
			lcTouchBatch(t, st, emptyTenant, emptyStop.StopID, time.Now().UTC().Add(-25*time.Hour))
			if _, err := st.PruneRunHistory(ctx, emptyTenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, StopReplayWindow: time.Hour,
			}); err != nil {
				t.Fatalf("prune empty expired batch: %v", err)
			}
			if _, found, _ := st.GetStopBatch(ctx, emptyTenant, "empty-batch"); found {
				t.Fatal("empty batch past max(StopReplayWindow,24h) survived prune")
			}

			// An expired empty run-scoped batch protects the run only while it is
			// retained; once the batch can leave, the terminal run leaves too.
			scopeTenant := lcTenant(t, st)
			scopeSession, scopeCard := lcSessionWithCard(t, st, scopeTenant)
			scopeRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: scopeTenant, SessionID: scopeSession, TaskID: scopeCard.TaskID})
			lcSetRun(t, st, scopeTenant, scopeRun.Run.RunID, RunStatusDone, 0, &old)
			emptyRunStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: scopeTenant, RequestID: "empty-run-batch",
				Scope: StopScope{Kind: StopScopeRun, RunID: &scopeRun.Run.RunID},
			})
			if err != nil || len(emptyRunStop.Targets) != 0 || emptyRunStop.Epoch != 1 {
				t.Fatalf("terminal run-scoped stop = %+v err=%v", emptyRunStop, err)
			}
			res, err = st.PruneRunHistory(ctx, scopeTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune terminal run with retained scope batch: %v", err)
			}
			if res.Runs != 0 {
				t.Fatalf("terminal scope run pruned while batch retained: %+v", res)
			}
			if _, err := st.GetRunRecord(ctx, scopeTenant, scopeRun.Run.RunID); err != nil {
				t.Fatalf("scope run missing: %v", err)
			}
			lcTouchBatch(t, st, scopeTenant, emptyRunStop.StopID, old)
			res, err = st.PruneRunHistory(ctx, scopeTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune terminal run after scope batch expires: %v", err)
			}
			if res.Runs != 1 || res.StopBatches != 1 {
				t.Fatalf("expired empty run batch prune = %+v, want 1 run / 1 batch", res)
			}
		})
	}
}

// TestLifecycleRetentionKeepsRecentRunReachedByOldBatch is the P1 timestamp
// regression: a Run reached only through an old stop batch must still be
// protected by its real updated_at. Each case starts from an old terminal seed
// Run selected by the seed query, so loadBatch/lockRunsForRetention really see
// the recent Run in the same old batch (a zero timestamp used to treat it as
// expired and delete it with the batch).
func TestLifecycleRetentionKeepsRecentRunReachedByOldBatch(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name+"/recent-target", func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			seed, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			recentRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "retention-old-batch-recent-target",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
			})
			if err != nil || len(stopRes.Targets) != 2 {
				t.Fatalf("stop targets = %+v err=%v, want old seed + recent target", stopRes, err)
			}
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			recent := time.Now().UTC().Add(-time.Minute)
			lcSetRun(t, st, tenant, seed.Run.RunID, RunStatusDone, 0, &old)
			lcSetRun(t, st, tenant, recentRun.Run.RunID, RunStatusDone, 0, &recent)
			lcTouchBatch(t, st, tenant, stopRes.StopID, old)
			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune recent target through old batch: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 || res.Cancels != 0 || res.Skipped == 0 {
				t.Fatalf("recent target prune = %+v, want old seed skipped and batch/tombstone/recent target kept", res)
			}
			if _, err := st.GetRunRecord(ctx, tenant, seed.Run.RunID); err != nil {
				t.Fatalf("old seed Run deleted while batch retained: %v", err)
			}
			if _, err := st.GetRunRecord(ctx, tenant, recentRun.Run.RunID); err != nil {
				t.Fatalf("recent target Run deleted: %v", err)
			}
			if _, found, _ := st.GetStopBatch(ctx, tenant, "retention-old-batch-recent-target"); !found {
				t.Fatal("old batch deleted while its recent target survived")
			}
		})

		t.Run(name+"/recent-scope", func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parent, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID,
			})
			if err != nil {
				t.Fatal(err)
			}
			childSession, childCard := lcSessionWithCard(t, st, tenant)
			child, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
				ParentRunID: &parent.Run.RunID, RootRunID: &parent.Run.RunID,
			})
			if err != nil {
				t.Fatal(err)
			}
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			recent := time.Now().UTC().Add(-time.Minute)
			// The scope Run (parent) is terminal and recent; the old batch's
			// only target is the old terminal child seed.
			lcSetRun(t, st, tenant, parent.Run.RunID, RunStatusDone, 0, &recent)
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "retention-old-batch-recent-scope",
				Scope: StopScope{Kind: StopScopeRootRun, RunID: &parent.Run.RunID},
			})
			if err != nil || len(stopRes.Targets) != 1 || stopRes.Targets[0].RunID != child.Run.RunID {
				t.Fatalf("root_run stop targets = %+v err=%v, want old child target only", stopRes, err)
			}
			lcSetRun(t, st, tenant, child.Run.RunID, RunStatusDone, 0, &old)
			lcTouchBatch(t, st, tenant, stopRes.StopID, old)
			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune recent scope through old batch: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 || res.Cancels != 0 || res.Skipped == 0 {
				t.Fatalf("recent scope prune = %+v, want old child skipped and batch/recent scope kept", res)
			}
			if _, err := st.GetRunRecord(ctx, tenant, parent.Run.RunID); err != nil {
				t.Fatalf("recent scope Run deleted: %v", err)
			}
			if _, err := st.GetRunRecord(ctx, tenant, child.Run.RunID); err != nil {
				t.Fatalf("old child target deleted while scope batch retained: %v", err)
			}
			if _, found, _ := st.GetStopBatch(ctx, tenant, "retention-old-batch-recent-scope"); !found {
				t.Fatal("old scope batch deleted while its recent Run survived")
			}
		})
	}
}

// TestLifecycleRetentionPaginationAndQueueStates pins the two P1 retention
// findings: a BatchSize smaller than the candidate set must be honored by each
// bounded pass (and every page must eventually drain), all session_run_queue
// states are removed with their Run, and a nonterminal target (even with an old
// batch/tombstone) keeps its batch and cancel tombstone until the Run reaches a
// terminal state.
func TestLifecycleRetentionPaginationAndQueueStates(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)

			// Five old terminal runs with BatchSize=2: one explicit page prunes at
			// most two and returns a cursor/HasMore; the production AllTenants
			// sweep then drains every remaining page without a manual loop.
			tenant := lcTenant(t, st)
			for i := 0; i < 5; i++ {
				session, card := lcSessionWithCard(t, st, tenant)
				run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
				if err != nil {
					t.Fatal(err)
				}
				lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 0, &old)
				lcInsertAttempt(t, st, tenant, RunAttemptRecord{
					AttemptID: uuid.New(), RunID: run.Run.RunID, Owner: "w1", LeaseEpoch: 1,
					Status: AttemptStatusSettled, Outcome: "done",
				})
			}
			page, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 2,
			})
			if err != nil {
				t.Fatalf("pagination first page: %v", err)
			}
			if page.Runs > 2 || page.Attempts > 2 {
				t.Fatalf("pagination first page = %+v, want at most 2 runs/attempts", page)
			}
			if !page.HasMore || page.NextCursor == nil {
				t.Fatalf("pagination first page = %+v, want HasMore and NextCursor", page)
			}
			total, err := st.PruneRunHistoryAllTenants(ctx, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 2,
			})
			if err != nil {
				t.Fatalf("pagination production drain: %v", err)
			}
			if total.Runs < 3 || total.Attempts < 3 {
				t.Fatalf("pagination production drain = %+v, want all remaining runs drained", total)
			}
			if total.HasMore || total.Capped {
				t.Fatalf("pagination production drain = %+v, want no residual backlog", total)
			}
			if n := lcCount(t, st, tenant, `SELECT count(*) FROM runs WHERE tenant_id = $1`); n != 0 {
				t.Fatalf("pagination runs after drain = %d, want 0", n)
			}

			// A terminal Run referenced by queued/promoted/canceled queue rows
			// loses those rows in the same prune (no FK cascade).
			queueTenant := lcTenant(t, st)
			for _, status := range []string{"queued", "promoted", "canceled"} {
				session, card := lcSessionWithCard(t, st, queueTenant)
				run, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: queueTenant, SessionID: session, TaskID: card.TaskID})
				lcSetRun(t, st, queueTenant, run.Run.RunID, RunStatusDone, 0, &old)
				lcExec(t, st, queueTenant, func(ctx context.Context, e *lcEngine) error {
					q := fmt.Sprintf(`INSERT INTO session_run_queue
						(tenant_id, session_id, seq, run_id, status, created_epoch, enqueued_at)
						VALUES (%s,%s,%s,%s,%s,0,%s)`,
						e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
					_, err := e.tx.Exec(ctx, q, e.d.uuidArg(queueTenant), e.d.uuidArg(session),
						int64(1), e.d.uuidArg(run.Run.RunID), status, e.d.timeArg(old))
					return err
				})
			}
			res, err := st.PruneRunHistory(ctx, queueTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("queue-state prune: %v", err)
			}
			if res.Runs != 3 || res.QueueRows != 3 {
				t.Fatalf("queue-state prune = %+v, want 3 runs / 3 queue rows", res)
			}
			if n := lcCount(t, st, queueTenant, `SELECT count(*) FROM session_run_queue WHERE tenant_id = $1`); n != 0 {
				t.Fatalf("queue rows after prune = %d, want 0", n)
			}

			// A nonterminal target keeps its old batch and run_cancels row; once
			// the Run terminalizes, both prune.
			liveTenant := lcTenant(t, st)
			liveSession, liveCard := lcSessionWithCard(t, st, liveTenant)
			liveRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: liveTenant, SessionID: liveSession, TaskID: liveCard.TaskID})
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: liveTenant, RequestID: "retention-nonterminal",
				Scope: StopScope{Kind: StopScopeRun, RunID: &liveRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop live run: %v", err)
			}
			// Simulate recovery-visible nonterminal state with an old batch.
			lcSetRun(t, st, liveTenant, liveRun.Run.RunID, RunStatusPending, 0, &old)
			lcTouchBatch(t, st, liveTenant, stopRes.StopID, old)
			res, err = st.PruneRunHistory(ctx, liveTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune nonterminal target: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 || res.Cancels != 0 {
				t.Fatalf("nonterminal target prune = %+v, want batch/tombstone/run kept", res)
			}
			if n := lcCount(t, st, liveTenant, `SELECT count(*) FROM run_cancels WHERE tenant_id = $1`); n != 1 {
				t.Fatalf("nonterminal run_cancels = %d, want 1", n)
			}
			lcSetRun(t, st, liveTenant, liveRun.Run.RunID, RunStatusDone, 0, &old)
			res, err = st.PruneRunHistory(ctx, liveTenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune after terminalization: %v", err)
			}
			if res.Runs != 1 || res.StopBatches != 1 || res.Cancels != 1 {
				t.Fatalf("terminalized prune = %+v, want run/batch/cancel removed", res)
			}
		})
	}
}

// TestLifecycleRetentionGuardedOldestPageDoesNotStarve is the P1-1 production
// drain regression: an oldest page full of guarded Runs must not pin the sweep
// to the same page. The guarded parents share one updated_at so the keyset
// cursor's run_id tie-break is exercised. A first explicit page with BatchSize=1
// selects only a guarded Run (zero progress), yet returns HasMore and a
// NextCursor; the production AllTenants drain then advances past both guards and
// prunes every later expired Run in the same sweep.
func TestLifecycleRetentionGuardedOldestPageDoesNotStarve(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			base := time.Now().UTC().Add(-100 * 24 * time.Hour)

			// Two oldest guarded parents (old terminal Runs with recent
			// terminal children) share updated_at=base and fill the oldest page.
			guarded := make([]uuid.UUID, 0, 2)
			recentChildren := make([]uuid.UUID, 0, 2)
			for i := 0; i < 2; i++ {
				parentSession, parentCard := lcSessionWithCard(t, st, tenant)
				parent, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID,
				})
				if err != nil {
					t.Fatal(err)
				}
				childSession, childCard := lcSessionWithCard(t, st, tenant)
				child, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
					ParentRunID: &parent.Run.RunID, RootRunID: &parent.Run.RunID,
				})
				if err != nil {
					t.Fatal(err)
				}
				lcSetRun(t, st, tenant, parent.Run.RunID, RunStatusDone, 0, &base)
				recent := time.Now().UTC().Add(-time.Minute)
				lcSetRun(t, st, tenant, child.Run.RunID, RunStatusDone, 0, &recent)
				guarded = append(guarded, parent.Run.RunID)
				recentChildren = append(recentChildren, child.Run.RunID)
			}

			// Five later expired terminal Runs behind the guarded oldest page.
			later := make([]uuid.UUID, 0, 5)
			for i := 0; i < 5; i++ {
				session, card := lcSessionWithCard(t, st, tenant)
				run, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: session, TaskID: card.TaskID,
				})
				if err != nil {
					t.Fatal(err)
				}
				at := base.Add(time.Duration(i+1) * time.Hour)
				lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 0, &at)
				later = append(later, run.Run.RunID)
			}

			first, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 1,
			})
			if err != nil {
				t.Fatalf("guarded oldest page: %v", err)
			}
			if first.Runs != 0 || first.Skipped != 1 {
				t.Fatalf("guarded oldest page = %+v, want 0 pruned / 1 skipped", first)
			}
			if !first.HasMore || first.NextCursor == nil {
				t.Fatalf("guarded oldest page = %+v, want HasMore + NextCursor advancing past guards", first)
			}

			res, err := st.PruneRunHistoryAllTenants(ctx, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 1,
			})
			if err != nil {
				t.Fatalf("production retention drain: %v", err)
			}
			if res.Runs < 5 {
				t.Fatalf("production drain result = %+v, want at least the 5 later Runs pruned", res)
			}
			if res.Capped || res.HasMore {
				t.Fatalf("production drain result = %+v, want complete sweep", res)
			}
			for _, id := range later {
				if _, err := st.GetRunRecord(ctx, tenant, id); err == nil {
					t.Fatalf("later expired Run %s was starved by guarded oldest page", id)
				}
			}
			for _, id := range guarded {
				if _, err := st.GetRunRecord(ctx, tenant, id); err != nil {
					t.Fatalf("guarded parent was deleted by production drain: %v", err)
				}
			}
			for _, id := range recentChildren {
				if _, err := st.GetRunRecord(ctx, tenant, id); err != nil {
					t.Fatalf("recent child was deleted by production drain: %v", err)
				}
			}
		})
	}
}

// TestLifecycleRetentionDefersOversizedOldBatch pins P2-1: an old stop batch
// whose target+scope cluster does not fit BatchSize must not expand the
// transaction past BatchSize. It is deferred (DeferredBatches), nothing in its
// cluster is pruned or partially locked, and a later pass with enough budget
// retires the whole batch atomically.
func TestLifecycleRetentionDefersOversizedOldBatch(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			runIDs := make([]uuid.UUID, 0, 5)
			for i := 0; i < 5; i++ {
				run, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: session, TaskID: card.TaskID,
				})
				if err != nil {
					t.Fatal(err)
				}
				runIDs = append(runIDs, run.Run.RunID)
			}
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "retention-oversized-batch",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
			})
			if err != nil || len(stopRes.Targets) != 5 {
				t.Fatalf("oversized stop = %+v err=%v, want 5 targets", stopRes, err)
			}
			for i, runID := range runIDs {
				at := old.Add(time.Duration(i) * time.Hour)
				lcSetRun(t, st, tenant, runID, RunStatusCanceled, 0, &at)
			}
			lcTouchBatch(t, st, tenant, stopRes.StopID, old)

			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 2,
			})
			if err != nil {
				t.Fatalf("prune oversized old batch: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 || res.Cancels != 0 {
				t.Fatalf("oversized batch prune = %+v, want nothing pruned with BatchSize=2", res)
			}
			if res.DeferredBatches == 0 {
				t.Fatalf("oversized batch prune = %+v, want DeferredBatches reported", res)
			}
			if res.Runs > 2 || res.Skipped > 2 {
				t.Fatalf("oversized batch prune touched more than BatchSize runs: %+v", res)
			}
			if _, found, err := st.GetStopBatch(ctx, tenant, "retention-oversized-batch"); err != nil || !found {
				t.Fatalf("deferred oversized batch found=%v err=%v, want retained", found, err)
			}
			if n := lcCount(t, st, tenant, `SELECT count(*) FROM runs WHERE tenant_id = $1`); n != 5 {
				t.Fatalf("runs after deferred prune = %d, want all 5", n)
			}

			drained, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{
				Retention: RunRetentionMinimum, BatchSize: 8,
			})
			if err != nil {
				t.Fatalf("prune oversized batch with larger BatchSize: %v", err)
			}
			if drained.Runs != 5 || drained.StopBatches != 1 || drained.Cancels != 5 {
				t.Fatalf("oversized batch larger-budget prune = %+v, want 5 runs / 1 batch / 5 cancels", drained)
			}
			if drained.DeferredBatches != 0 {
				t.Fatalf("oversized batch larger-budget prune = %+v, want no deferral", drained)
			}
			for _, table := range []string{"runs", "run_cancels", "stop_batches"} {
				if n := lcCount(t, st, tenant, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`); n != 0 {
					t.Fatalf("%s after larger-budget prune = %d, want 0", table, n)
				}
			}
		})
	}
}

// TestLifecycleRetentionKeepsOldBatchForLineageGuardedTarget is the P1-1
// regression: stop batches and their run_cancels must be evaluated against
// every target/scope Run's guards (including lineage) before deletion. An old
// terminal target protected by a surviving child keeps its old batch and cancel
// tombstone; once the guard clears, batch and target converge.
func TestLifecycleRetentionKeepsOldBatchForLineageGuardedTarget(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			tenant := lcTenant(t, st)
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parent, err := st.CreateRun(context.Background(), CreateRunRequest{
				TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID,
			})
			if err != nil {
				t.Fatal(err)
			}
			childSession, childCard := lcSessionWithCard(t, st, tenant)
			child, err := st.CreateRun(context.Background(), CreateRunRequest{
				TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
				ParentRunID: &parent.Run.RunID, RootRunID: &parent.Run.RunID,
			})
			if err != nil {
				t.Fatalf("create child run: %v", err)
			}
			stopRes, err := st.BeginStop(context.Background(), BeginStopRequest{
				TenantID: tenant, RequestID: "retention-lineage-batch",
				Scope: StopScope{Kind: StopScopeRun, RunID: &parent.Run.RunID},
			})
			if err != nil || stopRes.StopID == uuid.Nil {
				t.Fatalf("stop parent = %+v err=%v", stopRes, err)
			}
			lcSetRun(t, st, tenant, parent.Run.RunID, RunStatusDone, 0, &old)
			lcTouchBatch(t, st, tenant, stopRes.StopID, old)
			recent := time.Now().UTC()
			lcSetRun(t, st, tenant, child.Run.RunID, RunStatusDone, 0, &recent)

			res, err := st.PruneRunHistory(context.Background(), tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune guarded target with old batch: %v", err)
			}
			if res.Runs != 0 || res.StopBatches != 0 || res.Cancels != 0 {
				t.Fatalf("guarded-target prune = %+v, want batch/cancel/target kept", res)
			}
			if _, err := st.GetRunRecord(context.Background(), tenant, parent.Run.RunID); err != nil {
				t.Fatalf("guarded parent run deleted: %v", err)
			}
			if n := lcCount(t, st, tenant, `SELECT count(*) FROM run_cancels WHERE tenant_id = $1`); n != 1 {
				t.Fatalf("guarded parent run_cancels = %d, want 1", n)
			}
			if _, found, err := st.GetStopBatch(context.Background(), tenant, "retention-lineage-batch"); err != nil || !found {
				t.Fatalf("guarded target old batch found=%v err=%v, want retained", found, err)
			}

			// Once the child is old too, the set-based fixpoint retires the old
			// batch together with its tombstone and leaf-first prunes the child
			// then the parent in the same sweep; no mutual lineage/batch cycle.
			lcTouchRun(t, st, tenant, child.Run.RunID, old)
			res, err = st.PruneRunHistory(context.Background(), tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune after child old: %v", err)
			}
			if res.Runs != 2 || res.StopBatches != 1 || res.Cancels != 1 {
				t.Fatalf("follow-up prune = %+v, want child+parent+batch+cancel removed", res)
			}
			if _, err := st.GetRunRecord(context.Background(), tenant, parent.Run.RunID); err == nil {
				t.Fatal("parent survived after batch and child could retire jointly")
			}
			if _, found, _ := st.GetStopBatch(context.Background(), tenant, "retention-lineage-batch"); found {
				t.Fatal("old batch survived after its guarded target pruned")
			}
		})
	}
}

// TestLifecycleRetentionRetiresStopBatchCycles pins the P1-1 set-retirement
// regressions: mutually referencing expired batches, duplicate empty
// run-scoped batches, and a root/subtree batch targeting both parent and child
// all retire completely in one sweep instead of locking each other forever.
func TestLifecycleRetentionRetiresStopBatchCycles(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name+"/duplicate-empty-run-scoped-batches", func(t *testing.T) {
			ctx := context.Background()
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 0, &old)
			first, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "dup-empty-1",
				Scope: StopScope{Kind: StopScopeRun, RunID: &run.Run.RunID},
			})
			if err != nil || len(first.Targets) != 0 {
				t.Fatalf("first empty stop = %+v err=%v", first, err)
			}
			second, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "dup-empty-2",
				Scope: StopScope{Kind: StopScopeRun, RunID: &run.Run.RunID},
			})
			if err != nil || len(second.Targets) != 0 {
				t.Fatalf("second empty stop = %+v err=%v", second, err)
			}
			lcTouchBatch(t, st, tenant, first.StopID, old)
			lcTouchBatch(t, st, tenant, second.StopID, old)
			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune duplicate empty batches: %v", err)
			}
			if res.Runs != 1 || res.StopBatches != 2 {
				t.Fatalf("duplicate empty prune = %+v, want 1 run / 2 batches", res)
			}
			if n := lcCount(t, st, tenant, `SELECT count(*) FROM stop_batches WHERE tenant_id = $1`); n != 0 {
				t.Fatalf("stop_batches after duplicate empty prune = %d, want 0", n)
			}
		})

		t.Run(name+"/overlapping-target-batches", func(t *testing.T) {
			ctx := context.Background()
			old := time.Now().UTC().Add(-100 * 24 * time.Hour)
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			lcSetRun(t, st, tenant, run.Run.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: run.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: ptrTime(time.Now().UTC().Add(time.Hour)),
			})
			first, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "overlap-1",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
			})
			if err != nil || len(first.Targets) != 1 {
				t.Fatalf("first overlapping stop = %+v err=%v", first, err)
			}
			second, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "overlap-2",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
			})
			if err != nil || len(second.Targets) != 1 {
				t.Fatalf("second overlapping stop = %+v err=%v", second, err)
			}
			lcSetRun(t, st, tenant, run.Run.RunID, RunStatusCanceled, 1, &old)
			lcTouchBatch(t, st, tenant, first.StopID, old)
			lcTouchBatch(t, st, tenant, second.StopID, old)
			res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
			if err != nil {
				t.Fatalf("prune overlapping batches: %v", err)
			}
			if res.Runs != 1 || res.StopBatches != 2 || res.Cancels != 2 || res.Attempts != 1 {
				t.Fatalf("overlapping prune = %+v, want 1 run / 2 batches / 2 cancels / 1 attempt", res)
			}
			for _, table := range []string{"runs", "run_cancels", "stop_batches", "run_attempts"} {
				if n := lcCount(t, st, tenant, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`); n != 0 {
					t.Fatalf("%s after overlapping prune = %d, want 0", table, n)
				}
			}
		})

		for _, scopeKind := range []string{"root_run", "session_subtree"} {
			scopeKind := scopeKind
			t.Run(name+"/"+scopeKind+"-same-batch-parent-child", func(t *testing.T) {
				ctx := context.Background()
				old := time.Now().UTC().Add(-100 * 24 * time.Hour)
				tenant := lcTenant(t, st)
				parentSession, parentCard := lcSessionWithCard(t, st, tenant)
				parent, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID,
				})
				if err != nil {
					t.Fatal(err)
				}
				childSession, childCard := lcSessionWithCard(t, st, tenant)
				child, err := st.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
					ParentRunID: &parent.Run.RunID, RootRunID: &parent.Run.RunID,
				})
				if err != nil {
					t.Fatal(err)
				}
				if scopeKind == "session_subtree" {
					lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
						q := fmt.Sprintf(`UPDATE sessions SET spawn_parent_session_id = %s
							WHERE tenant_id = %s AND session_id = %s`,
							e.d.p(1), e.d.p(2), e.d.p(3))
						_, err := e.tx.Exec(ctx, q, e.d.uuidArg(parentSession),
							e.d.uuidArg(tenant), e.d.uuidArg(childSession))
						return err
					})
				}
				scope := StopScope{Kind: StopScopeRootRun, RunID: &parent.Run.RunID}
				if scopeKind == "session_subtree" {
					scope = StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession}
				}
				stopRes, err := st.BeginStop(ctx, BeginStopRequest{
					TenantID: tenant, RequestID: "lineage-" + scopeKind, Scope: scope,
				})
				if err != nil || len(stopRes.Targets) != 2 {
					t.Fatalf("stop parent+child = %+v err=%v, want 2 targets", stopRes, err)
				}
				lcSetRun(t, st, tenant, parent.Run.RunID, RunStatusDone, 0, &old)
				lcSetRun(t, st, tenant, child.Run.RunID, RunStatusDone, 0, &old)
				lcTouchBatch(t, st, tenant, stopRes.StopID, old)
				res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
				if err != nil {
					t.Fatalf("prune same-batch parent/child: %v", err)
				}
				if res.Runs != 2 || res.StopBatches != 1 || res.Cancels != 2 {
					t.Fatalf("same-batch parent/child prune = %+v, want 2 runs / 1 batch / 2 cancels", res)
				}
				for _, table := range []string{"runs", "run_cancels", "stop_batches"} {
					if n := lcCount(t, st, tenant, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`); n != 0 {
						t.Fatalf("%s after same-batch parent/child prune = %d, want 0", table, n)
					}
				}
			})
		}
	}
}

// TestLifecycleRetentionSchedulerSweepsAtBootAndOnTicks pins the production
// loop: the first sweep runs immediately, later sweeps repeat on the interval,
// and canceling the context stops the loop promptly.
func TestLifecycleRetentionSchedulerSweepsAtBootAndOnTicks(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "retention-loop.db"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		st.RunRunHistoryRetention(ctx, 20*time.Millisecond, nil)
	}()
	old := time.Now().UTC().Add(-100 * 24 * time.Hour)
	seedOldDoneRun := func(tenant uuid.UUID) uuid.UUID {
		t.Helper()
		session, card := lcSessionWithCard(t, st, tenant)
		run, err := st.CreateRun(context.Background(), CreateRunRequest{
			TenantID: tenant, SessionID: session, TaskID: card.TaskID,
		})
		if err != nil {
			t.Fatal(err)
		}
		lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 0, &old)
		return run.Run.RunID
	}
	waitPruned := func(tenant, runID uuid.UUID) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if n := lcCount(t, st, tenant, `SELECT count(*) FROM runs WHERE tenant_id = $1`); n == 0 {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("scheduler did not prune run %s", runID)
	}
	tenant := lcTenant(t, st)
	first := seedOldDoneRun(tenant)
	waitPruned(tenant, first)
	second := seedOldDoneRun(tenant)
	waitPruned(tenant, second)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retention scheduler did not stop after context cancellation")
	}
}
