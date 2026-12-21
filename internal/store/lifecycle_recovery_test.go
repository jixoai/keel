package store

// Batch 2 recovery/event tests (change: keel-durable-run-lifecycle, task 2.8).
// Recovery is the only writer for a canceling Run whose worker died: it must
// preserve terminal historical attempts, abandon only an expired active attempt,
// skip live attempts, write one deterministic run.canceled payload, and leave
// spawn-timeout placeholders reported as spawn_timeout rather than recovered.

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestLifecycleRecoverCancelingRunsDecisionTable(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			future := time.Now().UTC().Add(time.Minute)
			past := time.Now().UTC().Add(-time.Minute)

			newCanceling := func(status string, attempt RunAttemptRecord) (uuid.UUID, uuid.UUID, RunRecord) {
				session, card := lcSessionWithCard(t, st, tenant)
				run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
				if err != nil {
					t.Fatal(err)
				}
				lcSetRun(t, st, tenant, run.Run.RunID, RunStatusCanceling, 1, nil)
				if attempt.AttemptID != uuid.Nil {
					attempt.RunID = run.Run.RunID
					lcInsertAttempt(t, st, tenant, attempt)
				}
				return session, run.Run.RunID, run.Run
			}

			_, liveRun, _ := newCanceling(RunStatusCanceling, RunAttemptRecord{
				AttemptID: uuid.New(), Owner: "live", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: &future,
			})
			expiredSession, expiredRun, _ := newCanceling(RunStatusCanceling, RunAttemptRecord{
				AttemptID: uuid.New(), Owner: "expired", LeaseEpoch: 2,
				Status: AttemptStatusRunning, LeaseUntil: &past,
			})
			terminalSession, terminalRun, _ := newCanceling(RunStatusCanceling, RunAttemptRecord{
				AttemptID: uuid.New(), Owner: "terminal", LeaseEpoch: 3,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			abandonedSession, abandonedRun, _ := newCanceling(RunStatusCanceling, RunAttemptRecord{
				AttemptID: uuid.New(), Owner: "abandoned", LeaseEpoch: 4,
				Status: AttemptStatusAbandoned, Outcome: "abandoned",
			})
			missingSession, missingRun, _ := newCanceling(RunStatusCanceling, RunAttemptRecord{})

			changed, err := st.RecoverCancelingRuns(ctx, tenant, 20)
			if err != nil {
				t.Fatalf("recover canceling: %v", err)
			}
			if len(changed) != 4 {
				t.Fatalf("recovered targets = %+v, want 4 (live skipped)", changed)
			}
			recovered := map[uuid.UUID]StopTarget{}
			for _, target := range changed {
				recovered[target.RunID] = target
				if target.StatusBefore != RunStatusCanceling || target.StatusAfter != RunStatusCanceled ||
					!target.Terminal || target.Status != RunStatusCanceled {
					t.Fatalf("recovered target = %+v", target)
				}
			}
			for _, runID := range []uuid.UUID{expiredRun, terminalRun, abandonedRun, missingRun} {
				if _, ok := recovered[runID]; !ok {
					t.Fatalf("recovery missed %s: %+v", runID, recovered)
				}
			}
			if _, ok := recovered[liveRun]; ok {
				t.Fatalf("recovery terminalized the live attempt's Run: %+v", recovered[liveRun])
			}
			if row, err := st.GetRunRecord(ctx, tenant, liveRun); err != nil || row.Status != RunStatusCanceling {
				t.Fatalf("live run after recovery = %+v err=%v, want canceling", row, err)
			}
			liveAttempts, _ := st.RunAttempts(ctx, tenant, liveRun)
			if len(liveAttempts) != 1 || liveAttempts[0].Status != AttemptStatusRunning {
				t.Fatalf("live attempt after recovery = %+v", liveAttempts)
			}

			expiredAttempts, _ := st.RunAttempts(ctx, tenant, expiredRun)
			if len(expiredAttempts) != 1 || expiredAttempts[0].Status != AttemptStatusAbandoned ||
				expiredAttempts[0].Outcome != "abandoned" || expiredAttempts[0].EndedAt == nil {
				t.Fatalf("expired attempt after recovery = %+v", expiredAttempts)
			}
			terminalAttempts, _ := st.RunAttempts(ctx, tenant, terminalRun)
			if len(terminalAttempts) != 1 || terminalAttempts[0].Status != AttemptStatusSettled ||
				terminalAttempts[0].Outcome != "done" || terminalAttempts[0].EndedAt != nil {
				t.Fatalf("terminal attempt was rewritten: %+v", terminalAttempts)
			}
			abandonedAttempts, _ := st.RunAttempts(ctx, tenant, abandonedRun)
			if len(abandonedAttempts) != 1 || abandonedAttempts[0].Status != AttemptStatusAbandoned {
				t.Fatalf("abandoned attempt was rewritten: %+v", abandonedAttempts)
			}

			// Terminal historical attempts report attempt_terminal; the other
			// recovered rows (abandoned/absent/expired active) report recovered.
			expectEvent := func(session, runID uuid.UUID, outcome string, hasAttempt bool) {
				t.Helper()
				events := lcEvents(t, st, tenant, session, EventRunCanceled)
				if len(events) != 1 {
					t.Fatalf("run.canceled events for %s = %+v, want 1", runID, events)
				}
				ev := events[0]
				if ev["runId"] != runID.String() || ev["outcome"] != outcome ||
					ev["statusBefore"] != RunStatusCanceling || ev["statusAfter"] != RunStatusCanceled ||
					ev["status"] != RunStatusCanceled {
					t.Fatalf("run.canceled payload for %s = %+v", runID, ev)
				}
				_, has := ev["attemptId"]
				if has != hasAttempt {
					t.Fatalf("run.canceled attemptId presence for %s = %v, want %v: %+v", runID, has, hasAttempt, ev)
				}
			}
			expectEvent(expiredSession, expiredRun, CancelOutcomeRecovered, true)
			expectEvent(terminalSession, terminalRun, CancelOutcomeAttemptTerminal, true)
			expectEvent(abandonedSession, abandonedRun, CancelOutcomeRecovered, true)
			expectEvent(missingSession, missingRun, CancelOutcomeRecovered, false)

			// Idempotent sweep: only canceling rows are candidates; rerunning it
			// writes no second event or cancel row.
			again, err := st.RecoverCancelingRuns(ctx, tenant, 20)
			if err != nil || len(again) != 0 {
				t.Fatalf("second recovery = %+v err=%v, want no targets", again, err)
			}
			if events := lcEvents(t, st, tenant, expiredSession, EventRunCanceled); len(events) != 1 {
				t.Fatalf("second recovery duplicated events: %+v", events)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM run_cancels WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2)), []any{e.d.uuidArg(tenant), e.d.uuidArg(expiredRun)}
			}); n != 0 {
				t.Fatalf("recovery fabricated run_cancels rows: %d, want 0", n)
			}
		})
	}
}

func TestLifecycleRecoverSpawnTimeoutIsNotRecovered(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parentRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			childSession := lcSession(t, st, tenant)
			childCard, err := st.EnsureTaskCard(ctx, tenant, childSession, "")
			if err != nil {
				t.Fatal(err)
			}
			placeholder, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
				TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
				Kind: RunKindSubagent, SpawnParentSessionID: parentSession,
				SpawnParentRunID: parentRun.Run.RunID, SpawnRootRunID: parentRun.Run.RunID,
			})
			if err != nil {
				t.Fatalf("spawn placeholder: %v", err)
			}
			old := time.Now().UTC().Add(-time.Hour)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET updated_at = %s WHERE tenant_id = %s AND session_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, e.d.timeArg(old), e.d.uuidArg(tenant), e.d.uuidArg(childSession))
				return err
			})
			targets, err := st.RecoverSpawnTimeouts(ctx, tenant, time.Now().UTC().Add(time.Minute), 10)
			if err != nil {
				t.Fatalf("recover spawn timeouts: %v", err)
			}
			if len(targets) != 1 || targets[0].RunID != placeholder.RunID ||
				targets[0].StatusBefore != RunStatusQueued || !targets[0].Terminal {
				t.Fatalf("spawn timeout targets = %+v", targets)
			}
			row, err := st.GetRunRecord(ctx, tenant, placeholder.RunID)
			if err != nil || row.Status != RunStatusCanceled {
				t.Fatalf("spawn placeholder after timeout = %+v err=%v", row, err)
			}
			state, _ := st.GetSessionRunState(ctx, tenant, childSession)
			if state.SpawnState != SpawnStateCanceled || state.HeadRunID != nil {
				t.Fatalf("child state after timeout = %+v", state)
			}
			events := lcEvents(t, st, tenant, childSession, EventRunCanceled)
			if len(events) != 1 || events[0]["outcome"] != CancelOutcomeSpawnTimeout ||
				events[0]["statusBefore"] != RunStatusQueued || events[0]["statusAfter"] != RunStatusCanceled {
				t.Fatalf("spawn timeout event = %+v", events)
			}
			if _, hasAttempt := events[0]["attemptId"]; hasAttempt {
				t.Fatalf("spawn timeout fabricated attemptId: %+v", events[0])
			}
			again, err := st.RecoverSpawnTimeouts(ctx, tenant, time.Now().UTC().Add(time.Minute), 10)
			if err != nil || len(again) != 0 {
				t.Fatalf("second spawn timeout sweep = %+v err=%v", again, err)
			}
		})
	}
}

func TestLifecycleRecoverSpawnTimeoutUsesRunClockAndClearsDanglingHead(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			now := time.Now().UTC()

			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parentRun, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID,
			})
			if err != nil {
				t.Fatal(err)
			}
			child := lcSession(t, st, tenant)
			card, err := st.EnsureTaskCard(ctx, tenant, child, "")
			if err != nil {
				t.Fatal(err)
			}
			placeholder, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
				TenantID: tenant, SessionID: child, TaskID: card.TaskID,
				Kind: RunKindSubagent, SpawnParentSessionID: parentSession,
				SpawnParentRunID: parentRun.Run.RunID, SpawnRootRunID: parentRun.Run.RunID,
			})
			if err != nil {
				t.Fatal(err)
			}
			// A recent session touch must not postpone the placeholder timeout;
			// the Run's creation is the clock.
			oldRun := now.Add(-2 * time.Hour)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE runs SET created_at = %s WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, e.d.timeArg(oldRun), e.d.uuidArg(tenant), e.d.uuidArg(placeholder.RunID))
				return err
			})
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET updated_at = %s WHERE tenant_id = %s AND session_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, e.d.timeArg(now), e.d.uuidArg(tenant), e.d.uuidArg(child))
				return err
			})
			targets, err := st.RecoverSpawnTimeouts(ctx, tenant, now.Add(-time.Hour), 10)
			if err != nil || len(targets) != 1 || targets[0].RunID != placeholder.RunID {
				t.Fatalf("run-clock timeout = %+v err=%v", targets, err)
			}

			// A corrupt pending spawn state with a dangling head is canceled and
			// the pointer cleared, not left for the next sweep forever.
			dangling := lcSession(t, st, tenant)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET spawn_state = 'pending', head_run_id = %s,
					updated_at = %s WHERE tenant_id = %s AND session_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(uuid.New()), e.d.timeArg(now.Add(-2*time.Hour)),
					e.d.uuidArg(tenant), e.d.uuidArg(dangling))
				return err
			})
			if _, err := st.RecoverSpawnTimeouts(ctx, tenant, now, 10); err != nil {
				t.Fatalf("dangling head sweep: %v", err)
			}
			state, err := st.GetSessionRunState(ctx, tenant, dangling)
			if err != nil || state.SpawnState != SpawnStateCanceled || state.HeadRunID != nil {
				t.Fatalf("dangling head state = %+v err=%v", state, err)
			}
		})
	}
}
