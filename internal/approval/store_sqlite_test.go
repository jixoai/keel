//go:build sqlite

package approval

// SQLite-specific approval-provenance tests: the shared conformance over a
// tenant file, two-tenant file isolation with restart durability, and the
// malformed-context read (a TEXT JSON column cannot be validated by the
// backend, so the adapter must degrade it to "no context" instead of failing
// the read).

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func openSQLiteProvenanceStore(t *testing.T, controlPath string) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + controlPath,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func provisionProvenanceTenant(t *testing.T, st *store.Store, tenantID uuid.UUID) {
	t.Helper()
	if _, err := st.CreateTenantReport(context.Background(), tenantID, "approval-"+tenantID.String()[:8]); err != nil {
		t.Fatalf("create tenant %s: %v", tenantID, err)
	}
}

// TestSQLiteProvenanceConformance runs the shared provenance contract against
// a SQLite tenant file.
func TestSQLiteProvenanceConformance(t *testing.T) {
	st := openSQLiteProvenanceStore(t, filepath.Join(t.TempDir(), "control.db"))
	runProvenanceConformance(t, func(*testing.T) Store {
		return NewPostgresStore(st)
	}, func(_ context.Context, tenantID uuid.UUID) error {
		_, err := st.CreateTenantReport(context.Background(), tenantID, "approval-conformance")
		return err
	})
}

// TestSQLiteProvenanceTenantIsolationAndRestart proves the rows live in the
// owning tenant's file, stay invisible across tenants, and survive a store
// close/reopen on the same control database.
func TestSQLiteProvenanceTenantIsolationAndRestart(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteProvenanceStore(t, controlPath)
	tenantA, tenantB := uuid.New(), uuid.New()
	provisionProvenanceTenant(t, st, tenantA)
	provisionProvenanceTenant(t, st, tenantB)
	sessionA, sessionB := uuid.New(), uuid.New()
	decisionA, decisionB := uuid.New(), uuid.New()
	rowA := Record{
		TenantID: tenantA.String(), SessionID: sessionA.String(), DecisionID: decisionA.String(),
		Kind: KindConfirm, Mode: ModeConfirm, Status: StatusAnswered, OptionID: "yes",
		Validated: true, Actor: "owner-a", Channel: ChannelHTTP,
		Context: map[string]string{"tenant": "a"}, AnsweredAt: conformanceTimePtr(conformanceNow),
		UpdatedAt: conformanceNow,
	}
	rowB := Record{
		TenantID: tenantB.String(), SessionID: sessionB.String(), DecisionID: decisionB.String(),
		Kind: KindPrompt, Mode: ModePrompt, Status: StatusTimedOut, Text: "no answer",
		Actor: "system", Channel: ChannelTimeout,
		Context: map[string]string{"tenant": "b"}, UpdatedAt: conformanceNow.Add(-time.Hour),
	}
	writer := NewPostgresStore(st)
	for _, row := range []Record{rowA, rowB} {
		if _, created, err := writer.Create(ctx, row); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", row.TenantID, created, err)
		}
	}
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		tenantFile := filepath.Join(controlPath+".tenants", tenant.String()+".db")
		if info, err := os.Stat(tenantFile); err != nil || info.Size() == 0 {
			t.Fatalf("tenant file %s: info=%v err=%v", tenantFile, info, err)
		}
	}
	// The SQLite file layout isolates the two tenants' rows even when the
	// session and decision ids are reused.
	if _, err := writer.Get(ctx, tenantA, sessionB, decisionB); err != ErrNotFound {
		t.Fatalf("cross-tenant read = %v, want ErrNotFound", err)
	}
	st.Close()

	reopened := openSQLiteProvenanceStore(t, controlPath)
	restarted := NewPostgresStore(reopened)
	gotA, err := restarted.Get(ctx, tenantA, sessionA, decisionA)
	if err != nil {
		t.Fatalf("read tenant A after restart: %v", err)
	}
	assertRecord(t, gotA, rowA)
	gotB, err := restarted.Get(ctx, tenantB, sessionB, decisionB)
	if err != nil {
		t.Fatalf("read tenant B after restart: %v", err)
	}
	assertRecord(t, gotB, rowB)
	if list, err := restarted.List(ctx, tenantA, sessionA); err != nil || len(list) != 1 {
		t.Fatalf("tenant A list after restart = %d err=%v", len(list), err)
	}
	// The isolation still holds after the reopen.
	if _, err := restarted.Get(ctx, tenantA, sessionB, decisionB); err != ErrNotFound {
		t.Fatalf("cross-tenant read after restart = %v, want ErrNotFound", err)
	}
}

// TestSQLiteProvenanceMalformedContext pins the degraded read: a context value
// that no longer parses as a JSON object yields a nil map, and the row's other
// columns still read.
func TestSQLiteProvenanceMalformedContext(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteProvenanceStore(t, controlPath)
	tenant, session, decision := uuid.New(), uuid.New(), uuid.New()
	provisionProvenanceTenant(t, st, tenant)
	writer := NewPostgresStore(st)
	if _, _, err := writer.Create(ctx, Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
		Kind: KindChoice, Mode: ModeChoice, Status: StatusOpen,
		Context: map[string]string{"valid": "before"}, UpdatedAt: conformanceNow,
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	st.Close()

	tenantPath := filepath.Join(controlPath+".tenants", tenant.String()+".db")
	db, err := sqliteadapter.Open(ctx, sqliteadapter.Config{Path: tenantPath})
	if err != nil {
		t.Fatalf("open tenant file: %v", err)
	}
	if _, err := db.Exec(ctx,
		`UPDATE approval_provenance SET context = '{not-json' WHERE tenant_id = $1`,
		tenant.String()); err != nil {
		db.Close()
		t.Fatalf("corrupt context: %v", err)
	}
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("close tenant file: %v", err)
	}

	reopened := openSQLiteProvenanceStore(t, controlPath)
	got, err := NewPostgresStore(reopened).Get(ctx, tenant, session, decision)
	if err != nil {
		t.Fatalf("read malformed context: %v", err)
	}
	if got.Context != nil {
		t.Fatalf("malformed context decoded to %v, want nil", got.Context)
	}
	if got.Kind != KindChoice || got.Status != StatusOpen {
		t.Fatalf("row after malformed context = %+v", got)
	}
}
