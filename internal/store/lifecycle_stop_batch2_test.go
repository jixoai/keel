package store

// Batch 2 stop-protocol tests: idempotent replay, target/queue cleanup, the
// attempt decision table's missing rows, already-canceling targets across every
// scope, lineage overflow, and HTTP-child subtree inclusion. The existing
// lifecycle suite covers the primary pending/live/expired paths; these cases
// close the rows that task 2.5/2.7 call out explicitly.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func stopTestQueueStatus(t *testing.T, st *Store, tenant, runID uuid.UUID) string {
	t.Helper()
	var status string
	if err := st.runLifecycleTx(context.Background(), tenant, func(e *lcEngine) error {
		q := fmt.Sprintf(`SELECT status FROM session_run_queue WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2))
		return e.tx.QueryRow(context.Background(), q, e.d.uuidArg(tenant), e.d.uuidArg(runID)).Scan(&status)
	}); err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatalf("queue status: %v", err)
	}
	return status
}

func stopTestStopBatches(t *testing.T, st *Store, tenant uuid.UUID, requestID string) int64 {
	t.Helper()
	return lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
		return fmt.Sprintf(`SELECT count(*) FROM stop_batches WHERE tenant_id = %s AND request_id = %s`,
			e.d.p(1), e.d.p(2)), []any{e.d.uuidArg(tenant), requestID}
	})
}

func TestLifecycleStopReplayStableAndQueuedTarget(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)

			session, card := lcSessionWithCard(t, st, tenant)
			head, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			successor, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil || !successor.Queued {
				t.Fatalf("successor = %+v err=%v, want queued", successor, err)
			}
			first, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "replay-stable", Reason: "replay",
				Scope: StopScope{Kind: StopScopeRun, RunID: &head.Run.RunID},
			})
			if err != nil || first.Replayed || first.Epoch != 1 || len(first.Targets) != 1 {
				t.Fatalf("first stop = %+v err=%v", first, err)
			}
			replay, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "replay-stable", Reason: "different reason",
				Scope: StopScope{Kind: StopScopeRun, RunID: &head.Run.RunID},
			})
			if err != nil || !replay.Replayed || replay.StopID != first.StopID || replay.Epoch != first.Epoch ||
				len(replay.Targets) != 1 || replay.Targets[0].RunID != head.Run.RunID ||
				replay.Targets[0].StatusBefore != RunStatusPending ||
				replay.Targets[0].StatusAfter != RunStatusCanceled || !replay.Targets[0].Terminal {
				t.Fatalf("replay = %+v err=%v", replay, err)
			}
			if epoch, err := st.GetTenantStopEpoch(ctx, tenant); err != nil || epoch != 1 {
				t.Fatalf("epoch after replay = %d err=%v, want 1", epoch, err)
			}
			if n := stopTestStopBatches(t, st, tenant, "replay-stable"); n != 1 {
				t.Fatalf("stop_batches = %d, want 1", n)
			}
			if recs, err := st.ListRunCancels(ctx, tenant, first.StopID); err != nil || len(recs) != 1 {
				t.Fatalf("run_cancels after replay = %+v err=%v, want 1", recs, err)
			}
			if events := lcEvents(t, st, tenant, session, EventRunCanceled); len(events) != 1 {
				t.Fatalf("run.canceled after replay = %d, want 1", len(events))
			}
			if events := lcEvents(t, st, tenant, session, EventRunCancelRequested); len(events) != 0 {
				t.Fatalf("pending replay wrote run.cancel_requested: %+v", events)
			}
			if _, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "replay-stable",
				Scope: StopScope{Kind: StopScopeRun, RunID: &successor.Run.RunID},
			}); !errors.Is(err, ErrStopRequestConflict) {
				t.Fatalf("same id other scope = %v, want ErrStopRequestConflict", err)
			}

			// A queued target is still a target: queued->canceled, no attempt,
			// queue row canceled and queue fields cleared. When both head and
			// successor are targets the session head is cleared.
			queuedSession, queuedCard := lcSessionWithCard(t, st, tenant)
			queuedHead, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: queuedSession, TaskID: queuedCard.TaskID})
			queued, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: queuedSession, TaskID: queuedCard.TaskID})
			if err != nil || !queued.Queued {
				t.Fatalf("queued run = %+v err=%v", queued, err)
			}
			// A historical attempt on a queued Run must not be selected.
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: queued.Run.RunID, Owner: "old", LeaseEpoch: 9,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			queuedStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "queued-target", Scope: StopScope{Kind: StopScopeSession, SessionID: &queuedSession},
			})
			if err != nil {
				t.Fatalf("queued session stop: %v", err)
			}
			targets := lcTargetsByRun(queuedStop)
			if len(targets) != 2 {
				t.Fatalf("queued session targets = %+v, want head and successor", targets)
			}
			qt := targets[queued.Run.RunID]
			if qt.StatusBefore != RunStatusQueued || qt.StatusAfter != RunStatusCanceled ||
				!qt.Terminal || qt.AttemptID != nil {
				t.Fatalf("queued target = %+v", qt)
			}
			row, err := st.GetRunRecord(ctx, tenant, queued.Run.RunID)
			if err != nil || row.Status != RunStatusCanceled || row.QueueReason != "" || row.QueueBlockReason != "" {
				t.Fatalf("queued run after stop = %+v err=%v", row, err)
			}
			if status := stopTestQueueStatus(t, st, tenant, queued.Run.RunID); status != "canceled" {
				t.Fatalf("queued queue row status = %q, want canceled", status)
			}
			state, _ := st.GetSessionRunState(ctx, tenant, queuedSession)
			if state.HeadRunID != nil {
				t.Fatalf("head after both targets canceled = %+v, want nil", state)
			}
			attempts, err := st.RunAttempts(ctx, tenant, queued.Run.RunID)
			if err != nil || len(attempts) != 1 || attempts[0].Status != AttemptStatusSettled || attempts[0].Outcome != "done" {
				t.Fatalf("queued historical attempt was rewritten: %+v err=%v", attempts, err)
			}
			if headRow, err := st.GetRunRecord(ctx, tenant, queuedHead.Run.RunID); err != nil || headRow.Status != RunStatusCanceled {
				t.Fatalf("queued head = %+v err=%v", headRow, err)
			}
		})
	}
}

func TestLifecycleStopAttemptDecisionTableMissingRows(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)

			// Pending Run with a historical attempt: attempt_id stays NULL and the
			// historical row is untouched.
			pendingSession, pendingCard := lcSessionWithCard(t, st, tenant)
			pending, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: pendingSession, TaskID: pendingCard.TaskID})
			oldAttempt := uuid.New()
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: oldAttempt, RunID: pending.Run.RunID, Owner: "old", LeaseEpoch: 3,
				Status: AttemptStatusFailed, Outcome: "boom",
			})
			res, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "pending-history", Scope: StopScope{Kind: StopScopeRun, RunID: &pending.Run.RunID},
			})
			if err != nil {
				t.Fatalf("pending history stop: %v", err)
			}
			target := lcTargetsByRun(res)[pending.Run.RunID]
			if target.AttemptID != nil || target.StatusAfter != RunStatusCanceled {
				t.Fatalf("pending history target = %+v", target)
			}
			attempts, _ := st.RunAttempts(ctx, tenant, pending.Run.RunID)
			if len(attempts) != 1 || attempts[0].Status != AttemptStatusFailed || attempts[0].Outcome != "boom" {
				t.Fatalf("pending historical attempt = %+v", attempts)
			}
			if ev := lcEvents(t, st, tenant, pendingSession, EventRunCanceled); len(ev) != 1 ||
				ev[0]["outcome"] != CancelOutcomeQueuedCanceled {
				t.Fatalf("pending history event = %+v", ev)
			}

			// Running with no attempt at all: attempt_missing, no fabricated id.
			missingSession, missingCard := lcSessionWithCard(t, st, tenant)
			missing, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: missingSession, TaskID: missingCard.TaskID})
			lcSetRun(t, st, tenant, missing.Run.RunID, RunStatusRunning, 2, nil)
			res, err = st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "attempt-missing", Scope: StopScope{Kind: StopScopeRun, RunID: &missing.Run.RunID},
			})
			if err != nil {
				t.Fatalf("attempt missing stop: %v", err)
			}
			target = lcTargetsByRun(res)[missing.Run.RunID]
			if target.AttemptID != nil || target.StatusAfter != RunStatusCanceled {
				t.Fatalf("attempt missing target = %+v", target)
			}
			ev := lcEvents(t, st, tenant, missingSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptMissing {
				t.Fatalf("attempt missing event = %+v", ev)
			}
			if _, hasAttempt := ev[0]["attemptId"]; hasAttempt {
				t.Fatalf("attempt missing event fabricated attemptId: %+v", ev[0])
			}

			// Running with a historical abandoned attempt: snapshot the id,
			// outcome attempt_abandoned, never rewrite the row.
			abandonedSession, abandonedCard := lcSessionWithCard(t, st, tenant)
			abandoned, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: abandonedSession, TaskID: abandonedCard.TaskID})
			lcSetRun(t, st, tenant, abandoned.Run.RunID, RunStatusRunning, 1, nil)
			abandonedAttempt := uuid.New()
			ended := time.Now().UTC().Add(-time.Minute)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: abandonedAttempt, RunID: abandoned.Run.RunID, Owner: "old", LeaseEpoch: 4,
				Status: AttemptStatusAbandoned, Outcome: "abandoned", EndedAt: &ended,
			})
			res, err = st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "attempt-abandoned", Scope: StopScope{Kind: StopScopeRun, RunID: &abandoned.Run.RunID},
			})
			if err != nil {
				t.Fatalf("abandoned stop: %v", err)
			}
			target = lcTargetsByRun(res)[abandoned.Run.RunID]
			if target.AttemptID == nil || *target.AttemptID != abandonedAttempt || target.StatusAfter != RunStatusCanceled {
				t.Fatalf("abandoned target = %+v", target)
			}
			attempts, _ = st.RunAttempts(ctx, tenant, abandoned.Run.RunID)
			if len(attempts) != 1 || attempts[0].Status != AttemptStatusAbandoned ||
				attempts[0].Outcome != "abandoned" || attempts[0].EndedAt == nil {
				t.Fatalf("abandoned attempt was rewritten: %+v", attempts)
			}
			ev = lcEvents(t, st, tenant, abandonedSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptAbandoned ||
				ev[0]["attemptId"] != abandonedAttempt.String() {
				t.Fatalf("abandoned event = %+v", ev)
			}
		})
	}
}

func TestLifecycleStopAlreadyCancelingEveryScope(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			lcSetRun(t, st, tenant, run.Run.RunID, RunStatusCanceling, 1, nil)
			attemptID := uuid.New()
			future := time.Now().UTC().Add(time.Minute)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: attemptID, RunID: run.Run.RunID, Owner: "w", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: &future,
			})

			scopes := []struct {
				requestID string
				scope     StopScope
			}{
				{"canceling-run", StopScope{Kind: StopScopeRun, RunID: &run.Run.RunID}},
				{"canceling-session", StopScope{Kind: StopScopeSession, SessionID: &session}},
				{"canceling-subtree", StopScope{Kind: StopScopeSessionSubtree, SessionID: &session}},
				{"canceling-tenant", StopScope{Kind: StopScopeTenant}},
			}
			for i, tc := range scopes {
				res, err := st.BeginStop(ctx, BeginStopRequest{
					TenantID: tenant, RequestID: tc.requestID, Scope: tc.scope,
				})
				if err != nil {
					t.Fatalf("stop %s: %v", tc.requestID, err)
				}
				target, ok := lcTargetsByRun(res)[run.Run.RunID]
				if !ok || target.StatusBefore != RunStatusCanceling || target.StatusAfter != RunStatusCanceling ||
					target.Terminal || target.AttemptID == nil || *target.AttemptID != attemptID {
					t.Fatalf("%s target = %+v, want live canceling target", tc.requestID, target)
				}
				if n := len(lcEvents(t, st, tenant, session, EventRunCancelRequested)); n != i+1 {
					t.Fatalf("%s requested events = %d, want %d", tc.requestID, n, i+1)
				}
				if row, err := st.GetRunRecord(ctx, tenant, run.Run.RunID); err != nil || row.Status != RunStatusCanceling {
					t.Fatalf("%s run = %+v err=%v, want canceling", tc.requestID, row, err)
				}
			}

			// Once the active attempt expires, a stop terminalizes the same
			// canceling target and reports canceled rather than "unchanged".
			past := time.Now().UTC().Add(-time.Minute)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE run_attempts SET lease_until = %s WHERE tenant_id = %s AND attempt_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, e.d.timeArg(past), e.d.uuidArg(tenant), e.d.uuidArg(attemptID))
				return err
			})
			res, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "canceling-expired", Scope: StopScope{Kind: StopScopeRun, RunID: &run.Run.RunID},
			})
			if err != nil {
				t.Fatalf("expired canceling stop: %v", err)
			}
			target := lcTargetsByRun(res)[run.Run.RunID]
			if target.StatusBefore != RunStatusCanceling || target.StatusAfter != RunStatusCanceled ||
				!target.Terminal || target.AttemptID == nil || *target.AttemptID != attemptID {
				t.Fatalf("expired canceling target = %+v", target)
			}
			attempts, _ := st.RunAttempts(ctx, tenant, run.Run.RunID)
			if len(attempts) != 1 || attempts[0].Status != AttemptStatusAbandoned || attempts[0].Outcome != CancelOutcomeAttemptExpired {
				t.Fatalf("expired canceling attempt = %+v", attempts)
			}
			ev := lcEvents(t, st, tenant, session, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptExpired ||
				ev[0]["statusBefore"] != RunStatusCanceling {
				t.Fatalf("expired canceling event = %+v", ev)
			}
		})
	}
}

// TestLifecycleFinalizeCanceledDoesNotWriteLastError pins the separation between
// a stop reason and a failure: FinalizeCanceledRunTx terminalizes the Run but
// leaves last_error alone (the reason lives in run.canceled), on both backends.
func TestLifecycleFinalizeCanceledDoesNotWriteLastError(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			err = st.runLifecycleTx(ctx, tenant, func(e *lcEngine) error {
				return FinalizeCanceledRunTx(ctx, e.tx, st.sqlite != nil, tenant, session,
					CanceledRunFinalizeRequest{RunID: run.Run.RunID, Reason: "context canceled"},
					time.Now().UTC())
			})
			if err != nil {
				t.Fatalf("finalize canceled: %v", err)
			}
			record, err := st.GetRunRecord(ctx, tenant, run.Run.RunID)
			if err != nil || record.Status != RunStatusCanceled {
				t.Fatalf("run = %+v err=%v, want canceled", record, err)
			}
			if record.LastError != "" {
				t.Fatalf("last_error = %q, want empty; a stop reason is not a failure", record.LastError)
			}
		})
	}
}

func TestLifecycleStopSubtreeOverflowAndHTTPChild(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()

			// HTTP/direct child: a session with a known parent but no spawn
			// placeholder participates in session_subtree; a standalone session
			// does not.
			tenant := lcTenant(t, st)
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parentRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID})
			childSession, childCard := lcSessionWithCard(t, st, tenant)
			childRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID})
			if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
				TenantID: tenant, SessionID: childSession, ParentSessionID: parentSession,
				ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 10,
			}); err != nil {
				t.Fatalf("record HTTP child link: %v", err)
			}
			standaloneSession, standaloneCard := lcSessionWithCard(t, st, tenant)
			standalone, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: standaloneSession, TaskID: standaloneCard.TaskID})
			res, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "http-child", Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession},
			})
			if err != nil {
				t.Fatalf("HTTP child subtree stop: %v", err)
			}
			targets := lcTargetsByRun(res)
			if len(targets) != 2 || targets[parentRun.Run.RunID].RunID == uuid.Nil ||
				targets[childRun.Run.RunID].RunID == uuid.Nil {
				t.Fatalf("HTTP child targets = %+v, want parent and child", targets)
			}
			if _, ok := targets[standalone.Run.RunID]; ok {
				t.Fatal("subtree stop included the standalone session")
			}
			if row, err := st.GetRunRecord(ctx, tenant, standalone.Run.RunID); err != nil || row.Status != RunStatusPending {
				t.Fatalf("standalone after subtree stop = %+v err=%v", row, err)
			}

			// A child linked only by the legacy subagent_parent_session_id
			// projection (no spawn_parent_session_id) is still in the subtree.
			legacySession, legacyCard := lcSessionWithCard(t, st, tenant)
			legacyRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: legacySession, TaskID: legacyCard.TaskID})
			if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
				TenantID: tenant, SessionID: legacySession, ParentSessionID: parentSession,
				ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 10,
			}); err != nil {
				t.Fatalf("record legacy child link: %v", err)
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET spawn_parent_session_id = NULL
					WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(legacySession))
				return err
			})
			legacyStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "legacy-child",
				Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession},
			})
			if err != nil {
				t.Fatalf("legacy child subtree stop: %v", err)
			}
			if _, ok := lcTargetsByRun(legacyStop)[legacyRun.Run.RunID]; !ok {
				t.Fatalf("legacy child target missing: %+v", legacyStop.Targets)
			}

			// More than 64 sessions fails closed before any stop batch/epoch commits.
			overflowTenant := lcTenant(t, st)
			overflowParent, _ := lcSessionWithCard(t, st, overflowTenant)
			for i := 0; i < 64; i++ {
				child := lcSession(t, st, overflowTenant)
				if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
					TenantID: overflowTenant, SessionID: child, ParentSessionID: overflowParent,
					ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 1000,
				}); err != nil {
					t.Fatalf("record overflow child %d: %v", i, err)
				}
			}
			if _, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: overflowTenant, RequestID: "overflow",
				Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &overflowParent},
			}); !errors.Is(err, ErrLineageTooDeep) {
				t.Fatalf("overflow stop = %v, want ErrLineageTooDeep", err)
			}
			if epoch, err := st.GetTenantStopEpoch(ctx, overflowTenant); err != nil || epoch != 0 {
				t.Fatalf("overflow epoch = %d err=%v, want 0", epoch, err)
			}
			if n := stopTestStopBatches(t, st, overflowTenant, "overflow"); n != 0 {
				t.Fatalf("overflow stop_batches = %d, want 0", n)
			}
		})
	}
}
