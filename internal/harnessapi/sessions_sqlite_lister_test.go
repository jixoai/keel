package harnessapi

// The SQLite session list projection: title from the first user message, owner
// relation + account display name, shared flag, and keyset pagination over the
// per-tenant file.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteSessionListJoinAndPagination(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "sessions.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, otherTenant := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if created, err := st.CreateTenantReport(ctx, id, "sessions-"+id.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant: created=%v err=%v", created, err)
		}
	}
	owner, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner", DisplayName: "Owner Name", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "viewer", DisplayName: "Viewer", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}

	var sessions []uuid.UUID
	for i := 0; i < 3; i++ {
		sessionID := uuid.New()
		if err := st.CreateSession(ctx, tenant, sessionID); err != nil {
			t.Fatalf("create session: %v", err)
		}
		payload, _ := json.Marshal(map[string]any{"text": "first user message " + sessionID.String()})
		if _, err := st.AppendEvent(ctx, tenant, sessionID, "user.message", json.RawMessage(payload)); err != nil {
			t.Fatalf("append event: %v", err)
		}
		if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
			TenantID: tenant, ResourceType: "session", ResourceID: sessionID.String(),
			Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
			SubjectID: owner.ID.String(), CreatedBy: owner.ID,
		}); err != nil {
			t.Fatalf("owner relation: %v", err)
		}
		sessions = append(sessions, sessionID)
		// Distinct updated_at values make the keyset order deterministic.
		time.Sleep(2 * time.Millisecond)
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "session", ResourceID: sessions[0].String(),
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: viewer.ID.String(), CreatedBy: owner.ID,
	}); err != nil {
		t.Fatalf("viewer relation: %v", err)
	}

	lister := NewPGSessionLister(st)
	page, err := lister.ListSessionSummaries(ctx, tenant, 10, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Sessions) != 3 {
		t.Fatalf("sessions = %d, want 3", len(page.Sessions))
	}
	if page.Sessions[0].SessionID != sessions[2].String() {
		t.Fatalf("newest session = %s, want %s", page.Sessions[0].SessionID, sessions[2])
	}
	var sawShared bool
	for _, summary := range page.Sessions {
		if summary.OwnerAccountID != owner.ID.String() || summary.OwnerDisplayName != "Owner Name" {
			t.Fatalf("owner projection = %+v", summary)
		}
		if summary.Title == "" || summary.LastSeq != 1 {
			t.Fatalf("title/seq = %+v", summary)
		}
		if summary.SessionID == sessions[0].String() {
			sawShared = summary.Shared
		}
	}
	if !sawShared {
		t.Fatal("viewer relation did not mark the session shared")
	}

	// Keyset pagination: page one has the newest, page two the next, no overlap.
	first, err := lister.ListSessionSummaries(ctx, tenant, 1, "")
	if err != nil || len(first.Sessions) != 1 || !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page = %+v err=%v", first, err)
	}
	second, err := lister.ListSessionSummaries(ctx, tenant, 1, first.NextCursor)
	if err != nil || len(second.Sessions) != 1 || second.Sessions[0].SessionID == first.Sessions[0].SessionID {
		t.Fatalf("second page = %+v err=%v", second, err)
	}
	if _, err := lister.ListSessionSummaries(ctx, tenant, 1, "not-a-cursor"); err == nil {
		t.Fatal("malformed cursor was accepted")
	}

	// PG parity: owner_account_id falls back to sessions.account_id, but
	// owner_display_name is joined only through the owner relation. A session
	// with an account_id column and no relation therefore shows the id and no
	// display name.
	noOwner := uuid.New()
	if err := st.CreateSession(ctx, tenant, noOwner); err != nil {
		t.Fatalf("create no-owner session: %v", err)
	}
	if err := st.TenantScoped(ctx, tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET account_id = ?3, updated_at = updated_at + 1
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), noOwner.String(), owner.ID.String())
		return err
	}); err != nil {
		t.Fatalf("set account_id without relation: %v", err)
	}
	withNoOwner, err := lister.ListSessionSummaries(ctx, tenant, 10, "")
	if err != nil {
		t.Fatalf("list with no-owner session: %v", err)
	}
	var foundNoOwner bool
	for _, summary := range withNoOwner.Sessions {
		if summary.SessionID != noOwner.String() {
			continue
		}
		foundNoOwner = true
		if summary.OwnerAccountID != owner.ID.String() {
			t.Fatalf("no-owner owner id = %q, want %s", summary.OwnerAccountID, owner.ID)
		}
		if summary.OwnerDisplayName != "" {
			t.Fatalf("no-owner display name = %q, want empty (PG joins only the owner relation)", summary.OwnerDisplayName)
		}
	}
	if !foundNoOwner {
		t.Fatal("no-owner session missing from the page")
	}

	// Dangling head/last run pointers are two independent LEFT JOINs: the
	// session still appears once with an empty run status instead of vanishing.
	dangling := uuid.New()
	if err := st.CreateSession(ctx, tenant, dangling); err != nil {
		t.Fatalf("create dangling session: %v", err)
	}
	if err := st.TenantScoped(ctx, tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET head_run_id = ?3, last_run_id = ?4, updated_at = updated_at + 2
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), dangling.String(), uuid.NewString(), uuid.NewString())
		return err
	}); err != nil {
		t.Fatalf("set dangling pointers: %v", err)
	}
	withDangling, err := lister.ListSessionSummaries(ctx, tenant, 20, "")
	if err != nil {
		t.Fatalf("list with dangling pointers: %v", err)
	}
	var danglingSeen int
	for _, summary := range withDangling.Sessions {
		if summary.SessionID != dangling.String() {
			continue
		}
		danglingSeen++
		if summary.RunStatus != "" {
			t.Fatalf("dangling session runStatus = %q, want empty", summary.RunStatus)
		}
	}
	if danglingSeen != 1 {
		t.Fatalf("dangling session appearances = %d, want 1", danglingSeen)
	}

	// Tenant isolation: another tenant's file has no sessions.
	other, err := lister.ListSessionSummaries(ctx, otherTenant, 10, "")
	if err != nil || len(other.Sessions) != 0 {
		t.Fatalf("other tenant = %+v err=%v", other, err)
	}
}
