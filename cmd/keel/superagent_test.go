package main

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/superagent"
	"github.com/jixoai/keel/internal/toolsurface"
)

// TestSuperagentOperatorFailsClosed pins the console seam the live deployment
// wires: without a bridge it reports "not wired" (never allows), and without an
// authenticated principal it denies instead of guessing an actor.
func TestSuperagentOperatorFailsClosed(t *testing.T) {
	if err := (superagentOperator{}).AuthorizeOperator(context.Background(), uuid.New(), uuid.New(), "alice", "answer"); !errors.Is(err, superagent.ErrOperatorUnavailable) {
		t.Fatalf("nil bridge err = %v, want operator unavailable", err)
	}
	err := (superagentOperator{bridge: &accesswire.Bridge{}}).AuthorizeOperator(
		context.Background(), uuid.New(), uuid.New(), "alice", "answer")
	if !errors.Is(err, collab.ErrPermissionDenied) {
		t.Fatalf("unauthenticated err = %v, want permission denied", err)
	}
}

func TestSuperagentWorkerToolsIgnoreLegacyEnv(t *testing.T) {
	t.Setenv("KEEL_SUPERAGENT_SOURCE", "")
	backend := newSuperagentToolBackend()
	if tools := superagentWorkerModelTools(backend); len(tools) != 0 {
		t.Fatalf("disabled deployment registered %d worker tools", len(tools))
	}
	if tools := superagentWorkerModelTools(nil); len(tools) != 0 {
		t.Fatalf("missing backend registered %d worker tools", len(tools))
	}

	// Legacy module topology no longer registers product tools; the layered
	// module wiring lands with the merged config/storage branch.
	t.Setenv("KEEL_SUPERAGENT_SOURCE", superagent.SourceFixture)
	t.Setenv("KEEL_SUPERAGENT_ORCHESTRATOR_BOT", "orchestrator")
	t.Setenv("KEEL_SUPERAGENT_WORKER_BOT", "worker")
	if tools := superagentWorkerModelTools(backend); len(tools) != 0 {
		t.Fatalf("legacy env registered %d worker tools", len(tools))
	}
}

func TestSuperagentToolBackendFailsClosedWithoutOrchestrator(t *testing.T) {
	backend := newSuperagentToolBackend()
	_, err := backend.ReportFromWorker(context.Background(), harnessext.RunScope{
		TenantID: uuid.New(), SessionID: uuid.New(),
	}, toolsurface.SuperagentReport{State: "progress"})
	if err == nil {
		t.Fatal("report without an orchestrator succeeded")
	}
	var refusal *superagent.WorkerToolError
	if !errors.As(err, &refusal) || refusal.ToolCode() != string(superagent.WorkerToolUnavailable) {
		t.Fatalf("err = %v, want superagent_unavailable", err)
	}
}

// TestSuperagentCancelTreeStopsSessionRenewal pins the superagent cancellation
// seam: a cancelled worker tree notifies StopRenewals for the stopped root and
// each cancelled/settled descendant, and a nil runner still notifies the root
// session it was asked to cancel.
func TestSuperagentCancelTreeStopsSessionRenewal(t *testing.T) {
	var calls []string
	record := func(tenantID, sessionID string) {
		calls = append(calls, tenantID+"/"+sessionID)
	}
	tenantID, root := uuid.New(), uuid.New()
	// Nil runner: the seam still stops the named root session.
	calls = nil
	if err := (superagentTreeCanceller{stopRenewals: record}).CancelTree(context.Background(), tenantID, root, "stop"); err != nil {
		t.Fatalf("nil runner cancel: %v", err)
	}
	if len(calls) != 1 || calls[0] != tenantID.String()+"/"+root.String() {
		t.Fatalf("nil runner renewals = %v, want one for %s", calls, root)
	}
	// Real runner with an already-settled session: CancelSubtree reports the
	// root as settled and the tree seam stops renewal for it once.
	calls = nil
	runner := harnessext.NewSubagentRunner(harnessext.SubagentOptions{
		Control: harnessext.NewRunControl(statusReader{status: "cancelled"}, discardLogger()),
		Logger:  discardLogger(),
	})
	if err := (superagentTreeCanceller{runner: runner, stopRenewals: record}).CancelTree(context.Background(), tenantID, root, "stop"); err != nil {
		t.Fatalf("settled cancel: %v", err)
	}
	if len(calls) != 1 || calls[0] != tenantID.String()+"/"+root.String() {
		t.Fatalf("settled renewals = %v, want one for %s", calls, root)
	}
}

// TestSuperagentCancelTreeFailureDoesNotStopRenewals pins the tightened seam:
// a CancelSubtree result with no cancelled/settled ids (a failed or unwired
// cancel) is not a real stop and must not notify StopRenewals for the root.
func TestSuperagentCancelTreeFailureDoesNotStopRenewals(t *testing.T) {
	var calls []string
	record := func(tenantID, sessionID string) {
		calls = append(calls, tenantID+"/"+sessionID)
	}
	tenantID, root := uuid.New(), uuid.New()
	// No cancel seam wired: CancelSubtree reports the root as failed with no
	// cancelled/settled ids and the tree cancel is refused.
	runner := harnessext.NewSubagentRunner(harnessext.SubagentOptions{Logger: discardLogger()})
	err := (superagentTreeCanceller{runner: runner, stopRenewals: record}).CancelTree(
		context.Background(), tenantID, root, "stop")
	if err == nil {
		t.Fatal("CancelTree with an unwired cancel seam returned nil")
	}
	if len(calls) != 0 {
		t.Fatalf("failed cancel notified renewals: %v", calls)
	}
}
