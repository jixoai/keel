package store

import (
	"context"
	"fmt"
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
