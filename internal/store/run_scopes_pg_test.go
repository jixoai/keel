package store

// PostgreSQL parity for ListNonTerminalRunScopes. The SQLite test
// (run_scopes_sqlite_test.go) proves the status filter and tenant isolation;
// this test runs the same statements through the PostgreSQL dialect when
// KEEL_TEST_DSN is set. It is skipped otherwise (readyTestStore).
//
// The query deliberately returns only session identity: the Desk stop sweep
// cancels those rows durably and confirms termination by re-reading this same
// non-terminal set, so a synthetic run token is not part of the contract.

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestPGListNonTerminalRunScopes(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if created, err := st.CreateTenantReport(ctx, tenant, "pg-run-scopes"); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tenant, created, err)
		}
	}
	for tenant, session := range map[uuid.UUID]uuid.UUID{tenantA: sessionA, tenantB: sessionB} {
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session: %v", err)
		}
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatalf("enqueue run: %v", err)
		}
	}
	// A terminal row must be absent from the snapshot.
	doneSession := uuid.New()
	if err := st.CreateSession(ctx, tenantA, doneSession); err != nil {
		t.Fatalf("create done session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenantA, doneSession); err != nil {
		t.Fatalf("enqueue done session: %v", err)
	}
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenantA, doneSession, "test done"); err != nil || !cancelled {
		t.Fatalf("cancel queued: cancelled=%v err=%v", cancelled, err)
	}

	scopes, err := st.ListNonTerminalRunScopes(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].TenantID != tenantA || scopes[0].SessionID != sessionA {
		t.Fatalf("tenant A scopes = %+v", scopes)
	}
	if scopes[0].AttemptID == "" {
		t.Fatal("PG scope has no durable attempt identity")
	}
	other, err := st.ListNonTerminalRunScopes(ctx, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].TenantID != tenantB || other[0].SessionID != sessionB {
		t.Fatalf("tenant B scopes = %+v", other)
	}
	previous := scopes[0].AttemptID
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenantA, sessionA, "requeue"); err != nil || !cancelled {
		t.Fatalf("cancel for requeue: cancelled=%v err=%v", cancelled, err)
	}
	if _, err := st.RequeueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	requeued, err := st.ListNonTerminalRunScopes(ctx, tenantA)
	if err != nil || len(requeued) != 1 {
		t.Fatalf("requeued scopes = %+v err=%v", requeued, err)
	}
	if requeued[0].AttemptID == previous {
		t.Fatalf("requeue kept attempt identity %q", previous)
	}
	if cancelled, status, err := st.CancelRunAttempt(ctx, tenantA, sessionA, requeued[0].RunGeneration, "stop"); err != nil || !cancelled || status != "failed" {
		t.Fatalf("cancel run attempt = cancelled=%v status=%q err=%v", cancelled, status, err)
	}
}
