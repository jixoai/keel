package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// TestPostgresCoreSubsetRegression pins the same subset against a real
// PostgreSQL database (KEEL_TEST_DSN). It skips when the DSN is unset, exactly
// like the other PG store tests, and runs in the default (non-sqlite-tag)
// build so the PostgreSQL artifact is covered by the ordinary suite.
func TestPostgresCoreSubsetRegression(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, session, task := uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, statement := range []string{
			`DELETE FROM task_cards WHERE tenant_id = $1`,
			`DELETE FROM checkpoint_requests WHERE tenant_id = $1`,
			`DELETE FROM checkpoints WHERE tenant_id = $1`,
			`DELETE FROM submissions WHERE tenant_id = $1`,
			`DELETE FROM events WHERE tenant_id = $1`,
			`DELETE FROM sessions WHERE tenant_id = $1`,
			`DELETE FROM tenants WHERE tenant_id = $1`,
		} {
			if _, err := st.PoolForTest().Exec(cleanupCtx, statement, tenant); err != nil {
				t.Logf("cleanup %q: %v", statement, err)
			}
		}
	})

	created, err := st.CreateTenantReport(ctx, tenant, "pg-subset")
	if err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if created, err := st.CreateTenantReport(ctx, tenant, "pg-subset"); err != nil || created {
		t.Fatalf("repeat tenant: created=%v err=%v", created, err)
	}
	if record, found, err := st.GetTenant(ctx, tenant); err != nil || !found || record.Name != "pg-subset" {
		t.Fatalf("get tenant: %+v found=%v err=%v", record, found, err)
	}
	if exists, err := st.TenantExists(ctx, tenant); err != nil || !exists {
		t.Fatalf("tenant exists: %v %v", exists, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if ownership, err := st.GetSessionOwnership(ctx, tenant, session); err != nil || ownership.SessionID != session {
		t.Fatalf("ownership: %+v err=%v", ownership, err)
	}
	if seq, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "one"}); err != nil || seq != 1 {
		t.Fatalf("append 1: %d %v", seq, err)
	}
	if seq, inserted, err := st.AppendEventDedup(ctx, tenant, session, "assistant.message", map[string]string{"text": "two"}, "dedupe"); err != nil || !inserted || seq != 2 {
		t.Fatalf("append dedupe: %d %v %v", seq, inserted, err)
	}
	if seq, inserted, err := st.AppendEventDedup(ctx, tenant, session, "assistant.message", map[string]string{"text": "two"}, "dedupe"); err != nil || inserted || seq != 2 {
		t.Fatalf("dedupe replay: %d %v %v", seq, inserted, err)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, session); err != nil || latest != 2 {
		t.Fatalf("latest: %d %v", latest, err)
	}
	if events, err := st.LoadEvents(ctx, tenant, session, 0, 10); err != nil || len(events) != 2 {
		t.Fatalf("events: %d %v", len(events), err)
	}
	if err := st.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 2, KeptFromSeq: 1, Summary: "pg summary", TokensBefore: 5, TokensAfter: 2,
		PolicyVersion: "v1", RequestID: "pg-request",
	}); err != nil {
		t.Fatal(err)
	}
	if cp, found, err := st.LoadCheckpoint(ctx, tenant, session); err != nil || !found || cp.UptoSeq != 2 {
		t.Fatalf("checkpoint: %+v found=%v err=%v", cp, found, err)
	}
	if cp, found, err := st.CheckpointByRequest(ctx, tenant, session, "pg-request"); err != nil || !found || cp.UptoSeq != 2 {
		t.Fatalf("checkpoint by request: %+v found=%v err=%v", cp, found, err)
	}
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: task,
		Title: "pg card", Status: "open", Origin: "session", OriginSeq: 1, CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if card, err := st.GetTaskCardRow(ctx, tenant, session, task); err != nil || card.Title != "pg card" {
		t.Fatalf("card: %+v err=%v", card, err)
	}
	if cards, err := st.ListTaskCardRows(ctx, tenant, &session, nil, ""); err != nil || len(cards) != 1 {
		t.Fatalf("list cards: %d %v", len(cards), err)
	}
	if cards, err := st.ListTaskCardRowsInCreationOrder(ctx, tenant, session, 10); err != nil || len(cards) != 1 {
		t.Fatalf("creation order: %d %v", len(cards), err)
	}
	submissionID := uuid.New()
	if row, created, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenant, SessionID: session, SubmissionID: submissionID, RequestID: "pg-sub",
		Type: "input", Status: "queued", Detail: json.RawMessage(`{"answer":"yes"}`),
	}); err != nil || !created || row.SubmissionID != submissionID {
		t.Fatalf("create submission: %+v created=%v err=%v", row, created, err)
	}
	if row, err := st.GetSubmissionByRequest(ctx, tenant, session, "pg-sub"); err != nil || row.SubmissionID != submissionID {
		t.Fatalf("submission by request: %+v err=%v", row, err)
	}
	if subs, err := st.ListSubmissions(ctx, tenant, session); err != nil || len(subs) != 1 {
		t.Fatalf("list submissions: %d %v", len(subs), err)
	}
}
