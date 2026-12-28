package kernel

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestSQLiteDraftsLifecycle pins the durable streaming draft seam on SQLite:
// bounded chunk rows keyed by attempt, ordered listing, stale-attempt cleanup,
// commit cleanup and the per-session byte cap. Drafts never touch events.
func TestSQLiteDraftsLifecycle(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := Scope{TenantID: f.tenant, SessionID: f.session}

	for i := 1; i <= 3; i++ {
		if err := f.log.AppendDraft(ctx, f.tenant, f.session, DraftChunk{
			AttemptID: "attempt-a", Seq: int64(i), Kind: "text", Payload: strings.Repeat("a", 10),
		}); err != nil {
			t.Fatalf("append draft %d: %v", i, err)
		}
	}
	// Upserting the same attempt+seq updates instead of duplicating.
	if err := f.log.AppendDraft(ctx, f.tenant, f.session, DraftChunk{
		AttemptID: "attempt-a", Seq: 2, Kind: "text", Payload: "updated",
	}); err != nil {
		t.Fatalf("upsert draft: %v", err)
	}
	if err := f.log.AppendDraft(ctx, f.tenant, f.session, DraftChunk{
		AttemptID: "attempt-old", Seq: 1, Kind: "thinking", Payload: "stale",
	}); err != nil {
		t.Fatalf("append stale draft: %v", err)
	}
	chunks, err := f.log.ListDraft(ctx, f.tenant, f.session, "attempt-a", 10)
	if err != nil || len(chunks) != 3 || chunks[1].Payload != "updated" {
		t.Fatalf("ListDraft = %+v/%v", chunks, err)
	}

	// A new attempt discards stale attempts' drafts.
	removed, err := f.log.DeleteDraftAttemptsExcept(ctx, f.tenant, f.session, "attempt-a")
	if err != nil || removed != 1 {
		t.Fatalf("DeleteDraftAttemptsExcept = %d/%v, want 1", removed, err)
	}
	if stale, err := f.log.ListDraft(ctx, f.tenant, f.session, "attempt-old", 10); err != nil || len(stale) != 0 {
		t.Fatalf("stale drafts after discard = %+v/%v", stale, err)
	}

	// The byte cap removes the oldest chunks first (oldest created_at).
	oldChunk := DraftChunk{
		AttemptID: "attempt-a", Seq: 1, Kind: "text", Payload: strings.Repeat("x", 100),
		CreatedAt: time.Now().UTC().Add(-time.Hour),
	}
	if err := f.log.AppendDraft(ctx, f.tenant, f.session, oldChunk); err != nil {
		t.Fatal(err)
	}
	pruned, err := f.log.PruneDrafts(ctx, f.tenant, f.session, 30)
	if err != nil {
		t.Fatalf("PruneDrafts: %v", err)
	}
	if pruned == 0 {
		t.Fatal("PruneDrafts removed nothing over the cap")
	}

	// Commit cleanup removes the attempt's remaining chunks.
	deleted, err := f.log.DeleteDraftAttempt(ctx, f.tenant, f.session, "attempt-a")
	if err != nil || deleted != 2 {
		t.Fatalf("DeleteDraftAttempt = %d/%v, want 2 (prune removed the oldest chunk)", deleted, err)
	}
	left, err := f.log.ListDraft(ctx, f.tenant, f.session, "attempt-a", 10)
	if err != nil || len(left) != 0 {
		t.Fatalf("drafts after finalize = %+v/%v", left, err)
	}

	// Drafts are never event rows: the event log is still empty.
	if seq, err := f.log.LatestEventSeq(ctx, f.tenant, f.session); err != nil || seq != 0 {
		t.Fatalf("drafts leaked into the event log: seq=%d err=%v", seq, err)
	}
	_ = scope
}

// TestMemDraftsLifecycle pins the same lifecycle on the in-memory store.
func TestMemDraftsLifecycle(t *testing.T) {
	mem := NewMemStore()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	if err := mem.AppendDraft(ctx, tenant, session, DraftChunk{AttemptID: "a", Seq: 1, Kind: "text", Payload: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendDraft(ctx, tenant, session, DraftChunk{AttemptID: "b", Seq: 1, Kind: "text", Payload: "stale"}); err != nil {
		t.Fatal(err)
	}
	if n, err := mem.DeleteDraftAttemptsExcept(ctx, tenant, session, "a"); err != nil || n != 1 {
		t.Fatalf("DeleteDraftAttemptsExcept = %d/%v", n, err)
	}
	chunks, err := mem.ListDraft(ctx, tenant, session, "a", 10)
	if err != nil || len(chunks) != 1 || chunks[0].Payload != "hello" {
		t.Fatalf("ListDraft = %+v/%v", chunks, err)
	}
	if n, err := mem.DeleteDraftAttempt(ctx, tenant, session, "a"); err != nil || n != 1 {
		t.Fatalf("DeleteDraftAttempt = %d/%v", n, err)
	}
	// Prune removes oldest chunks until under cap.
	for i := 1; i <= 4; i++ {
		if err := mem.AppendDraft(ctx, tenant, session, DraftChunk{
			AttemptID: "c", Seq: int64(i), Kind: "text", Payload: strings.Repeat("x", 20),
			CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := mem.PruneDrafts(ctx, tenant, session, 30); err != nil || n != 3 {
		t.Fatalf("PruneDrafts = %d/%v, want 3", n, err)
	}
	left, _ := mem.ListDraft(ctx, tenant, session, "c", 10)
	if len(left) != 1 {
		t.Fatalf("chunks after prune = %d, want 1", len(left))
	}
}
