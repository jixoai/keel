//go:build sqlite

package store

// The command-invocation state machine against a real SQLite tenant file:
// once-per-requestId claim, expired-lease reclaim, the pending_decision ->
// running CAS, terminal round-trip and tenant/session isolation.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteCommandInvocationStateMachine(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "commands.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	row := CommandInvocation{
		TenantID: tenant, SessionID: session, RequestID: "req-1",
		Command: "compact", Source: "builtin", Actor: "account-1",
		Status: CommandStatusRunning, ArgsHash: "sha256:abc", ArgsBytes: 2,
	}
	first, inserted, err := st.ClaimCommandInvocation(ctx, row, time.Minute)
	if err != nil || !inserted {
		t.Fatalf("first claim: inserted=%v err=%v", inserted, err)
	}
	if first.TenantID != tenant || first.SessionID != session || first.RequestID != "req-1" {
		t.Fatalf("claimed row = %+v", first)
	}
	if first.ArgsHash != "sha256:abc" || first.ArgsBytes != 2 || first.Status != CommandStatusRunning {
		t.Fatalf("claimed fields = %+v", first)
	}
	if first.LeaseUntil == nil || first.LeaseUntil.Before(time.Now().Add(30*time.Second)) {
		t.Fatalf("lease until = %v, want a live lease", first.LeaseUntil)
	}

	again, inserted, err := st.ClaimCommandInvocation(ctx, row, time.Minute)
	if err != nil || inserted {
		t.Fatalf("repeat claim: inserted=%v err=%v", inserted, err)
	}
	if again.RequestID != "req-1" || again.Status != CommandStatusRunning {
		t.Fatalf("repeat claim row = %+v", again)
	}

	// Concurrent claims of one requestId: exactly one owner.
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	owners := 0
	for index := 0; index < workers; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			candidate := row
			candidate.RequestID = "req-concurrent"
			_, owned, err := st.ClaimCommandInvocation(ctx, candidate, time.Minute)
			if err != nil {
				t.Errorf("concurrent claim: %v", err)
				return
			}
			if owned {
				mu.Lock()
				owners++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if owners != 1 {
		t.Fatalf("concurrent owners = %d, want 1", owners)
	}

	// A terminal transition round-trips the result and clears the lease.
	result := json.RawMessage(`{"checkpointId":9}`)
	first.DurationMs = 42
	first.EventSeq = 3
	first.Result = result
	first.Status = CommandStatusOK
	if ok, err := st.TransitionCommandInvocation(ctx, first, CommandStatusRunning); err != nil || !ok {
		t.Fatalf("terminal transition = %v err=%v", ok, err)
	}
	stored, found, err := st.GetCommandInvocation(ctx, tenant, session, "req-1")
	if err != nil || !found {
		t.Fatalf("get = found=%v err=%v", found, err)
	}
	if stored.Status != CommandStatusOK || stored.DurationMs != 42 || stored.EventSeq != 3 ||
		stored.ArgsHash != "sha256:abc" || stored.LeaseUntil != nil {
		t.Fatalf("stored = %+v", stored)
	}
	var storedResult map[string]any
	if err := json.Unmarshal(stored.Result, &storedResult); err != nil || storedResult["checkpointId"] != float64(9) {
		t.Fatalf("stored result = %s (%v)", stored.Result, err)
	}

	// A terminal row cannot be transitioned again from running.
	if ok, err := st.TransitionCommandInvocation(ctx, first, CommandStatusRunning); err != nil || ok {
		t.Fatalf("repeat terminal transition = %v err=%v, want false", ok, err)
	}

	// A terminal row never regains a lease.
	if renewed, err := st.RenewCommandInvocation(ctx, tenant, session, "req-1", time.Minute); err != nil || renewed {
		t.Fatalf("renew terminal = %v err=%v", renewed, err)
	}

	// An expired running lease is reclaimed by exactly one replay.
	expired := row
	expired.RequestID = "req-expired"
	if _, owned, err := st.ClaimCommandInvocation(ctx, expired, 50*time.Millisecond); err != nil || !owned {
		t.Fatalf("claim with short lease: owned=%v err=%v", owned, err)
	}
	time.Sleep(120 * time.Millisecond)
	reclaimed, owned, err := st.ClaimCommandInvocation(ctx, expired, time.Minute)
	if err != nil || !owned {
		t.Fatalf("reclaim expired lease: owned=%v err=%v", owned, err)
	}
	if reclaimed.LeaseUntil == nil || reclaimed.LeaseUntil.Before(time.Now()) {
		t.Fatalf("reclaimed lease = %v, want a fresh live lease", reclaimed.LeaseUntil)
	}
	if _, owned, err := st.ClaimCommandInvocation(ctx, expired, time.Minute); err != nil || owned {
		t.Fatalf("second reclaim while the lease is live: owned=%v err=%v", owned, err)
	}

	// A live execution renews its lease; only a running row is renewable.
	if renewed, err := st.RenewCommandInvocation(ctx, tenant, session, "req-expired", time.Minute); err != nil || !renewed {
		t.Fatalf("renew running = %v err=%v", renewed, err)
	}

	// The pending_decision -> running CAS admits exactly one executor.
	pending := row
	pending.RequestID = "req-pending"
	pending.Status = CommandStatusPendingDecision
	if _, _, err := st.ClaimCommandInvocation(ctx, pending, time.Minute); err != nil {
		t.Fatalf("insert pending decision: %v", err)
	}
	claimed, owned, err := st.ClaimDecisionResult(ctx, tenant, session, "req-pending", time.Minute)
	if err != nil || !owned || claimed.Status != CommandStatusRunning {
		t.Fatalf("claim decision result: %+v owned=%v err=%v", claimed, owned, err)
	}
	// The row is running now; a second claim is not the owner.
	if _, owned, err := st.ClaimDecisionResult(ctx, tenant, session, "req-pending", time.Minute); err != nil {
		t.Fatalf("repeat claim decision result: %v", err)
	} else if owned {
		t.Fatal("second claim decision result also owned the execution")
	}

	// Foreign tenant and foreign session answer found=false.
	if _, found, err := st.GetCommandInvocation(ctx, uuid.New(), session, "req-1"); err != nil || found {
		t.Fatalf("foreign tenant get = found=%v err=%v", found, err)
	}
	if _, found, err := st.GetCommandInvocation(ctx, tenant, uuid.New(), "req-1"); err != nil || found {
		t.Fatalf("foreign session get = found=%v err=%v", found, err)
	}
	// A foreign tenant's claim writes nothing into this tenant's file.
	foreign := row
	foreign.TenantID = uuid.New()
	foreign.RequestID = "req-foreign"
	if err := st.CreateTenant(ctx, foreign.TenantID, "foreign"); err != nil {
		t.Fatalf("create foreign tenant: %v", err)
	}
	if _, _, err := st.ClaimCommandInvocation(ctx, foreign, time.Minute); err != nil {
		t.Fatalf("claim under the foreign tenant: %v", err)
	}
	if _, found, err := st.GetCommandInvocation(ctx, tenant, session, "req-foreign"); err != nil || found {
		t.Fatalf("foreign claim visible in this tenant: found=%v err=%v", found, err)
	}
}
