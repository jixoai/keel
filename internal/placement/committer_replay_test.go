package placement

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPreparePreflightLeavesNoRunOrSlot pins the 4.6 preflight contract: the
// former GatedCommitter wrapper is gone, and the replacement Prepare step may
// only ensure a placement fact. It must not create a Run, queue row, attempt or
// slot reservation; a crash after Prepare leaves only the placement row.
func TestPreparePreflightLeavesNoRunOrSlot(t *testing.T) {
	ctx := context.Background()
	svc, store := memService(t, Options{})
	tenant := uuid.New()
	group := mustGroup(t, svc, tenant, "preflight", 1)
	session := uuid.New()
	mustJoin(t, svc, tenant, session, group.GroupID, "runtime-1", time.Minute)
	gate := memGate(t, svc, "runtime-1", newTestSessions(true).state)

	if err := gate.Prepare(ctx, tenant, session); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if len(store.runs) != 0 {
		t.Fatalf("preflight created %d runs, want 0", len(store.runs))
	}
	if _, ok := store.runs[memSessionKey{tenant, session}]; ok {
		t.Fatal("preflight reserved a run slot")
	}
	// The placement fact itself is untouched (the live lease is not stolen or
	// advanced by a read-only preflight).
	if got := store.placements[memSessionKey{tenant, session}]; got.WorkerID != "runtime-1" {
		t.Fatalf("placement worker = %q, want runtime-1", got.WorkerID)
	}
}
