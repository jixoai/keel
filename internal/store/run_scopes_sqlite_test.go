package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func TestSQLiteListNonTerminalRunScopes(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "run-scopes.db"))
	ctx := context.Background()
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)
	failedSession := uuid.New()
	if err := st.CreateSession(ctx, tenantA, failedSession); err != nil {
		t.Fatalf("create failed session: %v", err)
	}

	if err := st.EnqueueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("enqueue tenant A: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenantA, failedSession); err != nil {
		t.Fatalf("enqueue failed session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenantB, sessionB); err != nil {
		t.Fatalf("enqueue tenant B: %v", err)
	}
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenantA, failedSession, "test stop"); err != nil || !cancelled {
		t.Fatalf("cancel queued run: cancelled=%v err=%v", cancelled, err)
	}

	scopes, err := st.ListNonTerminalRunScopes(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].TenantID != tenantA || scopes[0].SessionID != sessionA {
		t.Fatalf("scopes = %+v, want only tenant A's non-terminal run", scopes)
	}
	if scopes[0].AttemptID == "" {
		t.Fatal("scope has no durable attempt identity")
	}
	if scopes[0].AttemptAutomatic {
		t.Fatal("a fresh EnqueueRun was classified automatic")
	}
	other, err := st.ListNonTerminalRunScopes(ctx, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].SessionID != sessionB {
		t.Fatalf("tenant B scopes = %+v", other)
	}

	// A new run after the previous attempt is terminal gets a new durable
	// generation; the stop sweep uses this to avoid cancelling the new run.
	previous := scopes[0].AttemptID
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenantA, sessionA, "new task"); err != nil || !cancelled {
		t.Fatalf("cancel session A: cancelled=%v err=%v", cancelled, err)
	}
	if err := st.EnqueueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("re-enqueue session A: %v", err)
	}
	next, err := st.ListNonTerminalRunScopes(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].AttemptID == "" || next[0].AttemptID == previous {
		t.Fatalf("new run attempt = %+v, want a new generation (previous %q)", next, previous)
	}

	// Requeue is a fresh attempt opportunity and must change the generation.
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenantA, sessionA, "requeue"); err != nil || !cancelled {
		t.Fatalf("cancel for requeue: cancelled=%v err=%v", cancelled, err)
	}
	if _, err := st.RequeueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("requeue session A: %v", err)
	}
	requeued, err := st.ListNonTerminalRunScopes(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	if len(requeued) != 1 || requeued[0].AttemptID == next[0].AttemptID {
		t.Fatalf("requeue attempt = %+v, want a new generation (previous %q)", requeued, next[0].AttemptID)
	}
	if !requeued[0].AttemptAutomatic {
		t.Fatal("a RequeueRun was not classified automatic")
	}
}

func TestSQLiteCancelRunAttemptGeneration(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "cancel-attempt.db"))
	ctx := context.Background()
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	scopes, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(scopes) != 1 {
		t.Fatalf("scopes = %+v err=%v", scopes, err)
	}
	if cancelled, status, err := st.CancelRunAttempt(ctx, tenant, session, scopes[0].RunGeneration+1, "stop"); err != nil || cancelled || status == "" {
		t.Fatalf("wrong generation cancel = cancelled=%v status=%q err=%v", cancelled, status, err)
	}
	if cancelled, status, err := st.CancelRunAttempt(ctx, tenant, session, scopes[0].RunGeneration, "stop"); err != nil || !cancelled || status != "failed" {
		t.Fatalf("matching generation cancel = cancelled=%v status=%q err=%v", cancelled, status, err)
	}
	left, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(left) != 0 {
		t.Fatalf("after cancel scopes = %+v err=%v", left, err)
	}
}

func TestSQLiteEnqueueRepairDoesNotAdvanceWithoutInput(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "enqueue-repair.db"))
	ctx := context.Background()
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	first, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(first) != 1 {
		t.Fatalf("first = %+v err=%v", first, err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	second, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(second) != 1 {
		t.Fatalf("second = %+v err=%v", second, err)
	}
	if second[0].RunGeneration != first[0].RunGeneration {
		t.Fatalf("repair enqueue advanced generation without input: %d -> %d",
			first[0].RunGeneration, second[0].RunGeneration)
	}
}

// TestSQLiteEnqueueRepairAfterWakeShape covers the store-side repair after a
// wake-shaped row: the real kernel wake path (including the grouped fast path)
// is exercised in internal/kernel.
func TestSQLiteEnqueueRepairAfterWakeShape(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "wake-generation.db"))
	ctx := context.Background()
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	before, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(before) != 1 {
		t.Fatalf("before = %+v err=%v", before, err)
	}
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenant, session, "old attempt"); err != nil || !cancelled {
		t.Fatalf("cancel old: %v %v", cancelled, err)
	}
	backend, ok := st.sqlite.(*sqliteBackend)
	if !ok {
		t.Fatal("not sqlite backend")
	}
	// Production kernel wake for a new user.message: status pending + pending_input.
	if err := backend.withTenantWrite(ctx, tenant, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE runs SET status = 'pending', pending_input = 1, updated_at = updated_at
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), session.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// HTTP repair/enqueue after the committed input must see a new identity.
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	after, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(after) != 1 {
		t.Fatalf("after = %+v err=%v", after, err)
	}
	if after[0].AttemptID == before[0].AttemptID {
		t.Fatalf("new user task kept pre-stop identity: before=%q after=%q", before[0].AttemptID, after[0].AttemptID)
	}
	if after[0].RunGeneration != before[0].RunGeneration+1 {
		t.Fatalf("wake + enqueue generation = %d, want exactly one advance from %d", after[0].RunGeneration, before[0].RunGeneration)
	}
	if after[0].AttemptAutomatic {
		t.Fatal("a new user wake task was classified automatic")
	}

	// The production kernel advances the generation and marks it assigned in the
	// same transaction as the wake. The following EnqueueRun repair must not
	// advance the same input a second time.
	wakeGeneration := after[0].RunGeneration + 1
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenant, session, "old attempt"); err != nil || !cancelled {
		t.Fatalf("cancel for kernel wake: %v %v", cancelled, err)
	}
	if err := backend.withTenantWrite(ctx, tenant, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE runs SET status = 'pending', pending_input = 1,
			        run_generation = ?3, run_generation_assigned = 1,
			        run_wake_generation = ?3, attempt_automatic = 0,
			        updated_at = updated_at
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), session.String(), wakeGeneration)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	woken, err := st.ListNonTerminalRunScopes(ctx, tenant)
	if err != nil || len(woken) != 1 {
		t.Fatalf("after production wake = %+v err=%v", woken, err)
	}
	if woken[0].RunGeneration != wakeGeneration {
		t.Fatalf("enqueue double-advanced the production wake: got %d want %d", woken[0].RunGeneration, wakeGeneration)
	}
}
