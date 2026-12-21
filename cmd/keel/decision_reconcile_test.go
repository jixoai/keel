package main

// Production decision-reconcile test: the serve sweep must page the tenant's
// open decisions, read the owning Run row, and cancel a question whose Run is
// already canceled. This is the crash-window backstop, exercised through the
// same wiring keel serve starts (SQLite tenant-file store, tasks decision rows).

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

func TestRunDecisionCancelReconcileCancelsCanceledRunQuestion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "decision-reconcile.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "reconcile-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	card, err := st.EnsureTaskCard(ctx, tenant, session, "")
	if err != nil {
		t.Fatalf("ensure card: %v", err)
	}
	run, err := st.CreateRun(ctx, store.CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: logger,
	})
	t.Cleanup(broker.Close)
	decision, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RunID: run.Run.RunID.String(),
		RequestID: "reconcile-production", Kind: "clarify", Prompt: "Proceed?",
		Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}},
		Timeout: time.Hour,
	})
	if err != nil {
		t.Fatalf("open decision: %v", err)
	}
	runID := run.Run.RunID
	if _, err := st.BeginStop(ctx, store.BeginStopRequest{
		TenantID: tenant, RequestID: "reconcile-production-stop",
		Scope: store.StopScope{Kind: store.StopScopeRun, RunID: &runID},
	}); err != nil {
		t.Fatalf("stop run: %v", err)
	}

	sweepCtx, cancelSweep := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runDecisionCancelReconcile(sweepCtx, st, broker, logger)
	}()
	decisionID := uuid.MustParse(decision.DecisionID)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		row, found := broker.Get(ctx, tenant, session, decisionID)
		if found && row.Status == harnessext.DecisionCancelled {
			cancelSweep()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("reconcile did not stop after cancellation")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancelSweep()
	<-done
	row, found := broker.Get(ctx, tenant, session, decisionID)
	t.Fatalf("decision after sweep = %+v found=%v, want cancelled", row, found)
}
