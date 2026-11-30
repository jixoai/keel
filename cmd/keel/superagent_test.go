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
