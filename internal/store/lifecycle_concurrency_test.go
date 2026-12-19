package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestLifecycleEpochLockInterleavings pins the lock order deterministic double
// connection interleavings on both backends:
//
//   - Run creation takes the shared stop epoch before the session lock; a
//     concurrent BeginStop waits, then sees and cancels the newly committed Run.
//   - BeginStop takes the exclusive epoch first; a concurrent Run creation
//     waits, observes the new epoch, and its Run is outside stop's target set.
func TestLifecycleEpochLockInterleavings(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()

			t.Run("create commits while stop waits", func(t *testing.T) {
				tenant := lcTenant(t, st)
				session, card := lcSessionWithCard(t, st, tenant)
				txn, err := st.BeginSessionCreatingRun(ctx, tenant, session)
				if err != nil {
					t.Fatalf("begin creating run: %v", err)
				}
				created, err := txn.CreateRun(ctx, CreateRunRequest{
					TenantID: tenant, SessionID: session, TaskID: card.TaskID, Kind: RunKindUserTurn,
				})
				if err != nil {
					_ = txn.Rollback(ctx)
					t.Fatalf("create run in txn: %v", err)
				}
				if txn.Epoch() != 0 || created.Run.CreatedEpoch != 0 {
					t.Fatalf("creation epoch = txn %d run %d, want 0", txn.Epoch(), created.Run.CreatedEpoch)
				}
				type stopOutcome struct {
					res StopResult
					err error
				}
				stopCh := make(chan stopOutcome, 1)
				go func() {
					res, err := st.BeginStop(ctx, BeginStopRequest{
						TenantID: tenant, RequestID: "stop-after-create",
						Scope: StopScope{Kind: StopScopeTenant, ResourceID: tenant},
					})
					stopCh <- stopOutcome{res, err}
				}()
				select {
				case out := <-stopCh:
					_ = txn.Rollback(ctx)
					t.Fatalf("BeginStop completed while the creating transaction held the epoch lock: %+v err=%v", out.res, out.err)
				case <-time.After(150 * time.Millisecond):
				}
				if err := txn.Commit(ctx); err != nil {
					t.Fatalf("commit creating run: %v", err)
				}
				var out stopOutcome
				select {
				case out = <-stopCh:
				case <-time.After(10 * time.Second):
					t.Fatal("BeginStop did not finish after the creating transaction committed")
				}
				if out.err != nil {
					t.Fatalf("BeginStop: %v", out.err)
				}
				if out.res.Replayed || out.res.Epoch != 1 {
					t.Fatalf("stop result = %+v, want epoch 1", out.res)
				}
				targets := lcTargetsByRun(out.res)
				target, ok := targets[created.Run.RunID]
				if !ok {
					t.Fatalf("stop targets = %+v, want the committed run %s", out.res.Targets, created.Run.RunID)
				}
				if target.StatusBefore != RunStatusPending || target.StatusAfter != RunStatusCanceled || !target.Terminal {
					t.Fatalf("stop target = %+v", target)
				}
				row, err := st.GetRunRecord(ctx, tenant, created.Run.RunID)
				if err != nil || row.Status != RunStatusCanceled {
					t.Fatalf("created run after stop = %+v err=%v, want canceled", row, err)
				}
			})

			t.Run("stop commits while create waits", func(t *testing.T) {
				tenant := lcTenant(t, st)
				session, card := lcSessionWithCard(t, st, tenant)
				tx, sqlite, cleanup, err := st.beginLifecycleTx(ctx, tenant)
				if err != nil {
					t.Fatalf("begin stop transaction: %v", err)
				}
				if cleanup != nil {
					defer cleanup()
				}
				defer tx.Rollback(ctx)
				e, err := newLCEngine(ctx, tx, sqlite, tenant, time.Now().UTC())
				if err != nil {
					t.Fatalf("new lifecycle engine: %v", err)
				}
				stopRes, err := e.beginStop(ctx, BeginStopRequest{
					TenantID: tenant, RequestID: "stop-before-create",
					Scope: StopScope{Kind: StopScopeTenant, ResourceID: tenant},
				})
				if err != nil {
					t.Fatalf("begin stop inside tx: %v", err)
				}
				if stopRes.Epoch != 1 || len(stopRes.Targets) != 0 {
					t.Fatalf("held stop = %+v, want epoch 1 and no targets", stopRes)
				}
				type createOutcome struct {
					created CreatedRun
					err     error
				}
				createCh := make(chan createOutcome, 1)
				go func() {
					created, err := st.CreateRun(ctx, CreateRunRequest{
						TenantID: tenant, SessionID: session, TaskID: card.TaskID, Kind: RunKindUserTurn,
					})
					createCh <- createOutcome{created, err}
				}()
				select {
				case out := <-createCh:
					t.Fatalf("CreateRun completed while BeginStop held the exclusive epoch lock: %+v err=%v", out.created, out.err)
				case <-time.After(150 * time.Millisecond):
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatalf("commit stop transaction: %v", err)
				}
				var created createOutcome
				select {
				case created = <-createCh:
				case <-time.After(10 * time.Second):
					t.Fatal("CreateRun did not finish after BeginStop committed")
				}
				if created.err != nil {
					t.Fatalf("CreateRun after stop: %v", created.err)
				}
				if created.created.Run.CreatedEpoch != stopRes.Epoch {
					t.Fatalf("created_epoch = %d, want the committed stop epoch %d",
						created.created.Run.CreatedEpoch, stopRes.Epoch)
				}
				if created.created.Run.CreatedEpoch <= 0 {
					t.Fatalf("created_epoch = %d, want positive", created.created.Run.CreatedEpoch)
				}
				// The stopped batch only targets created_epoch < E, so this new run
				// stays pending even though its session/tenant was stopped before it
				// existed.
				row, err := st.GetRunRecord(ctx, tenant, created.created.Run.RunID)
				if err != nil || row.Status != RunStatusPending {
					t.Fatalf("new run after stop = %+v err=%v, want pending", row, err)
				}
				// Replaying the stop batch still reports no targets and the same epoch.
				replay, err := st.BeginStop(ctx, BeginStopRequest{
					TenantID: tenant, RequestID: "stop-before-create",
					Scope: StopScope{Kind: StopScopeTenant, ResourceID: tenant},
				})
				if err != nil || !replay.Replayed || replay.Epoch != stopRes.Epoch || len(replay.Targets) != 0 {
					t.Fatalf("replayed stop = %+v err=%v", replay, err)
				}
				if _, err := st.GetRunRecord(ctx, tenant, uuid.Nil); err == nil {
					t.Fatal("nil run id unexpectedly resolved")
				}
			})
		})
	}
}

// TestLifecycleConcurrentStopSameRequestAllocatesOneEpoch pins the idempotent
// stop batch under a same-key race: both callers converge on one stop_id, one
// epoch, and one target set, and the tenant epoch advances exactly once.
func TestLifecycleConcurrentStopSameRequestAllocatesOneEpoch(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: session, TaskID: card.TaskID, Kind: RunKindUserTurn,
			})
			if err != nil {
				t.Fatalf("create run: %v", err)
			}
			type stopOutcome struct {
				res StopResult
				err error
			}
			start := make(chan struct{})
			outcomes := make(chan stopOutcome, 2)
			for i := 0; i < 2; i++ {
				go func() {
					<-start
					res, err := st.BeginStop(ctx, BeginStopRequest{
						TenantID: tenant, RequestID: "same-stop",
						Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
					})
					outcomes <- stopOutcome{res, err}
				}()
			}
			close(start)
			var first, second stopOutcome
			for i := 0; i < 2; i++ {
				select {
				case out := <-outcomes:
					if i == 0 {
						first = out
					} else {
						second = out
					}
				case <-time.After(10 * time.Second):
					t.Fatal("concurrent BeginStop did not finish")
				}
			}
			if first.err != nil || second.err != nil {
				t.Fatalf("concurrent stops = %v / %v", first.err, second.err)
			}
			if first.res.StopID != second.res.StopID || first.res.Epoch != second.res.Epoch ||
				first.res.Epoch != 1 {
				t.Fatalf("stop outcomes = %+v / %+v, want one stop_id and epoch 1", first.res, second.res)
			}
			if first.res.Replayed == second.res.Replayed {
				t.Fatalf("replayed flags = %v / %v, want exactly one replay", first.res.Replayed, second.res.Replayed)
			}
			if len(first.res.Targets) != 1 || len(second.res.Targets) != 1 ||
				first.res.Targets[0].RunID != run.Run.RunID || second.res.Targets[0].RunID != run.Run.RunID {
				t.Fatalf("targets = %+v / %+v, want run %s", first.res.Targets, second.res.Targets, run.Run.RunID)
			}
			epoch, err := st.GetTenantStopEpoch(ctx, tenant)
			if err != nil || epoch != 1 {
				t.Fatalf("tenant stop epoch = %d err=%v, want 1", epoch, err)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM stop_batches WHERE tenant_id = %s AND request_id = 'same-stop'`,
					e.d.p(1)), []any{e.d.uuidArg(tenant)}
			}); n != 1 {
				t.Fatalf("stop_batches rows = %d, want 1", n)
			}
		})
	}
}
