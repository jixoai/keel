package store

// Task-projection freshness primitives (jixoai/keel#137): the ledger/projection
// head probe and the atomic event+card apply on SQLite (the only backend, issue
// #749).
//
// The probe tests pin the two sequences the repair compares. The atomicity
// tests pin the property the repair relies on: the event row and its card row
// are one transaction, so a mid-apply failure leaves neither — never a card
// behind its own event (a state a head comparison cannot see).

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func sqliteSessionOf(t *testing.T, st *Store, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	session := uuid.New()
	if err := st.CreateSession(context.Background(), tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func TestSQLiteTaskProjectionProbe(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "probe.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	created := appendSQLiteEvent(t, st, tenant, session, "task.created")
	updated := appendSQLiteEvent(t, st, tenant, session, "task.updated")
	// A non-task event at the head must not move the task probe.
	appendSQLiteEvent(t, st, tenant, session, "user.message")

	head, err := st.TaskLedgerSeq(ctx, tenant, session, 0)
	if err != nil {
		t.Fatalf("task ledger seq: %v", err)
	}
	if head != updated {
		t.Fatalf("task ledger head = %d, want the newest task.* seq %d (a user.message must not count)", head, updated)
	}
	before, err := st.TaskLedgerSeq(ctx, tenant, session, updated)
	if err != nil {
		t.Fatalf("task ledger seq before: %v", err)
	}
	if before != created {
		t.Fatalf("task ledger seq below %d = %d, want %d", updated, before, created)
	}
	none, err := st.TaskLedgerSeq(ctx, tenant, session, created)
	if err != nil {
		t.Fatalf("task ledger seq below the first: %v", err)
	}
	if none != 0 {
		t.Fatalf("task ledger seq below the first task event = %d, want 0", none)
	}

	if seq, err := st.TaskProjectionSeq(ctx, tenant, session); err != nil || seq != 0 {
		t.Fatalf("empty projection head = %d (%v), want 0", seq, err)
	}
	if err := st.ApplyTaskProjection(ctx, tenant, session, TaskEventRow{
		TenantID: tenant, SessionID: session, Seq: updated, TaskID: uuid.New(),
		Kind: "task.updated", Payload: []byte(`{"taskId":"x"}`),
	}, nil); err != nil {
		t.Fatalf("apply event: %v", err)
	}
	if seq, err := st.TaskProjectionSeq(ctx, tenant, session); err != nil || seq != updated {
		t.Fatalf("projection head = %d (%v), want %d", seq, err, updated)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 1 {
		t.Fatalf("projection count = %d (%v), want 1", count, err)
	}
}

// TestSQLiteApplyTaskProjectionIsAtomic fails the card half of the pair and
// proves the event row does not survive: the (tenant, task) uniqueness of
// task_cards is violated by a card that already lives in another session, and
// the rollback must take the task_events insert with it.
func TestSQLiteApplyTaskProjectionIsAtomic(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "atomic.db"))
	tenant, sessionA := mustCreateSQLiteScope(t, st)
	sessionB := sqliteSessionOf(t, st, tenant)
	taskID := uuid.New()

	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: sessionA, TaskID: taskID,
		Title: "already here", Status: "open", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatalf("seed card: %v", err)
	}
	// The same task id in another session of the tenant violates
	// task_cards_tenant_task on the second statement of the transaction.
	err := st.ApplyTaskProjection(ctx, tenant, sessionB, TaskEventRow{
		TenantID: tenant, SessionID: sessionB, Seq: 7, TaskID: taskID,
		Kind: "task.created", Payload: []byte(`{"taskId":"` + taskID.String() + `"}`),
	}, &TaskCardRow{
		TenantID: tenant, SessionID: sessionB, TaskID: taskID,
		Title: "conflicting", Status: "open", CreatedSeq: 7, UpdatedSeq: 7,
	})
	if err == nil {
		t.Fatalf("apply accepted a card that violates the tenant-wide task uniqueness")
	}
	if count, countErr := st.CountTaskEvents(ctx, tenant, sessionB); countErr != nil || count != 0 {
		t.Fatalf("session B projection rows after the failed apply = %d (%v), want 0: the event row outlived its card row", count, countErr)
	}
	// Session A is untouched by the refused write.
	card, err := st.GetTaskCardRow(ctx, tenant, sessionA, taskID)
	if err != nil || card.Title != "already here" {
		t.Fatalf("seeded card = %+v (%v), want it unchanged", card, err)
	}
}

func appendSQLiteEvent(t *testing.T, st *Store, tenant, session uuid.UUID, kind string) int64 {
	t.Helper()
	seq, err := st.AppendEvent(context.Background(), tenant, session, kind, map[string]any{"text": kind})
	if err != nil {
		t.Fatalf("append %s: %v", kind, err)
	}
	return seq
}
