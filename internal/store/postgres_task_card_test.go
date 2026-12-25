package store

// The PostgreSQL statement's projection guard, mirroring the SQLite test:
// an older upsert (a replayed create/update) must not move parent_task_id,
// status or updated_at back after a newer reparent. It skips without
// KEEL_TEST_DSN, like the other PostgreSQL store tests.

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestPostgresTaskCardUpsertDoesNotRollBackNewerParent(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, session, taskID := uuid.New(), uuid.New(), uuid.New()
	parentA, parentB := uuid.New(), uuid.New()
	parent := func(id uuid.UUID) *uuid.UUID { return &id }

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, statement := range []string{
			`DELETE FROM task_cards WHERE tenant_id = $1`,
			`DELETE FROM sessions WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE tenant_id = $1`,
		} {
			if _, err := st.PoolForTest().Exec(cleanupCtx, statement, tenant); err != nil {
				t.Logf("cleanup %q: %v", statement, err)
			}
		}
	})
	if created, err := st.CreateTenantReport(ctx, tenant, "pg-task-parent"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}

	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentA), Title: "card", Status: "open", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentB), Title: "card", Status: "in_progress", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 2,
	}); err != nil {
		t.Fatal(err)
	}
	before, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatal(err)
	}

	// A replayed create (seq 1, parent A) arrives after the reparent.
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentA), Title: "card", Status: "open", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	card, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if card.ParentTaskID == nil || *card.ParentTaskID != parentB {
		t.Fatalf("parent after stale upsert = %v, want B %s", card.ParentTaskID, parentB)
	}
	if card.Status != "in_progress" || card.UpdatedSeq != 2 {
		t.Fatalf("card after stale upsert = %+v", card)
	}
	if !card.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at moved on a stale upsert: %s -> %s", before.UpdatedAt, card.UpdatedAt)
	}
}
