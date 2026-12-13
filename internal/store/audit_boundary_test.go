package store

// The audit read's upper bound is EXCLUSIVE (created_at < to). A caller that
// wants "everything committed" must therefore send an upper bound strictly
// after the last write; harnessapi's default `to = now + 1µs` exists for that
// reason. This pins the predicate so a future "simplification" to <= (or a
// dropped bound) is a visible change instead of a silent Windows-only read
// race: at equal timestamps the row is invisible.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func auditBoundaryStore(t *testing.T) (*Store, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := Open(ctx, Config{
		Backend: BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "audit-boundary.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "audit-boundary"); err != nil {
		t.Fatal(err)
	}
	return st, tenant
}

func TestAuditReadUpperBoundIsExclusive(t *testing.T) {
	ctx := context.Background()
	st, tenant := auditBoundaryStore(t)
	actor := uuid.New()
	if _, err := st.RecordAuthEvent(ctx, AuthEvent{
		TenantID: tenant, ActorAccountID: &actor, Kind: AuthEventSessionFrozen, Result: AuthResultOK,
		Detail: map[string]any{"action": "freeze"},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventSessionFrozen}, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v err=%v", rows, err)
	}
	written := rows[0].CreatedAt

	// Exactly at the written instant: excluded (the exclusive bound).
	page, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{
		Kinds: []string{AuthEventSessionFrozen}, To: written,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 0 {
		t.Fatalf("a row at exactly To was returned: %+v", page.Events)
	}

	// One microsecond later: included. This is the harnessapi default.
	page, err = st.QueryAuditEvents(ctx, tenant, AuditReadFilter{
		Kinds: []string{AuthEventSessionFrozen}, To: written.Add(time.Microsecond),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("a row before To+1µs was not returned: %+v", page.Events)
	}
}
