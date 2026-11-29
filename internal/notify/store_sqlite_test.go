//go:build sqlite

package notify

// SQLite-specific notification tests: the shared conformance over a tenant
// file, two-tenant file isolation with restart durability, GetAny's operator
// scan over tenant files, and the malformed-JSON reads (consumers must fail
// the read; a malformed push degrades to nil, matching the previous PG scan).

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

func openSQLiteNotificationStore(t *testing.T, controlPath string) *store.Store {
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

// TestSQLiteNotificationConformance runs the shared notification contract
// against a SQLite tenant file.
func TestSQLiteNotificationConformance(t *testing.T) {
	st := openSQLiteNotificationStore(t, filepath.Join(t.TempDir(), "control.db"))
	runNotificationConformance(t, func(*testing.T) Store {
		return NewPostgresStore(st)
	}, func(_ context.Context, tenantID uuid.UUID) error {
		_, err := st.CreateTenantReport(context.Background(), tenantID, "notify-conformance")
		return err
	})
}

// TestSQLiteNotificationTenantIsolationAndRestart proves the rows live in the
// owning tenant's file, stay invisible across tenants, and survive a store
// close/reopen on the same control database.
func TestSQLiteNotificationTenantIsolationAndRestart(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteNotificationStore(t, controlPath)
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "notify-"+tenant.String()[:8]); err != nil {
			t.Fatalf("create tenant %s: %v", tenant, err)
		}
	}
	sessionA, sessionB := uuid.New(), uuid.New()
	expires := notifyConformanceNow.Add(time.Hour)
	rowA := Notification{
		NotificationID: uuid.New().String(), TenantID: tenantA.String(), SessionID: sessionA.String(),
		Title: "A", Text: "tenant a", Status: StatusDelivered,
		CreatedAt: notifyConformanceNow, Deadline: notifyConformanceNow.Add(time.Minute),
		Consumers: []Consumer{{
			ID: "mail", Kind: ConsumerURL, AckCapable: true,
			TokenHash: "sha256:a", TokenExpiresAt: &expires,
		}},
		UpdatedAt: notifyConformanceNow,
	}
	rowB := Notification{
		NotificationID: uuid.New().String(), TenantID: tenantB.String(), SessionID: sessionB.String(),
		Title: "B", Text: "tenant b", Status: StatusCreated,
		CreatedAt: notifyConformanceNow.Add(-time.Hour),
		Deadline:  notifyConformanceNow.Add(-30 * time.Minute),
		UpdatedAt: notifyConformanceNow.Add(-time.Hour),
	}
	writer := NewPostgresStore(st)
	for _, row := range []Notification{rowA, rowB} {
		if _, created, err := writer.Create(ctx, row); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", row.NotificationID, created, err)
		}
	}
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		tenantFile := filepath.Join(controlPath+".tenants", tenant.String()+".db")
		if info, err := os.Stat(tenantFile); err != nil || info.Size() == 0 {
			t.Fatalf("tenant file %s: info=%v err=%v", tenantFile, info, err)
		}
	}
	// A route-less GetAny resolves the owning file.
	if got, err := writer.GetAny(ctx, uuid.MustParse(rowB.NotificationID)); err != nil || got.TenantID != tenantB.String() {
		t.Fatalf("get any before restart = %+v err=%v", got, err)
	}
	st.Close()

	reopened := openSQLiteNotificationStore(t, controlPath)
	restarted := NewPostgresStore(reopened)
	gotA, err := restarted.Get(ctx, tenantA, uuid.MustParse(rowA.NotificationID))
	if err != nil {
		t.Fatalf("read tenant A after restart: %v", err)
	}
	assertNotification(t, gotA, rowA)
	gotB, err := restarted.Get(ctx, tenantB, uuid.MustParse(rowB.NotificationID))
	if err != nil {
		t.Fatalf("read tenant B after restart: %v", err)
	}
	assertNotification(t, gotB, rowB)
	if _, err := restarted.GetAny(ctx, uuid.MustParse(rowA.NotificationID)); err != nil {
		t.Fatalf("get any tenant A after restart: %v", err)
	}
	if _, err := restarted.GetAny(ctx, uuid.MustParse(rowB.NotificationID)); err != nil {
		t.Fatalf("get any tenant B after restart: %v", err)
	}
	// Cross-tenant reads and the per-tenant list still isolate the files.
	if _, err := restarted.Get(ctx, tenantA, uuid.MustParse(rowB.NotificationID)); err != ErrNotFound {
		t.Fatalf("cross-tenant read after restart = %v, want ErrNotFound", err)
	}
	if list, err := restarted.List(ctx, tenantA, nil, 10); err != nil || len(list) != 1 ||
		list[0].NotificationID != rowA.NotificationID {
		t.Fatalf("tenant A list after restart = %+v err=%v", list, err)
	}
}

// TestSQLiteNotificationMalformedJSON pins the two read behaviors: a consumer
// array that no longer parses fails the read, while a malformed push record
// degrades to nil (the previous PostgreSQL scanner did the same).
func TestSQLiteNotificationMalformedJSON(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteNotificationStore(t, controlPath)
	tenant, session := uuid.New(), uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "notify-malformed"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	id := uuid.New()
	writer := NewPostgresStore(st)
	if _, _, err := writer.Create(ctx, Notification{
		NotificationID: id.String(), TenantID: tenant.String(), SessionID: session.String(),
		Text: "malformed", Status: StatusDelivered, CreatedAt: notifyConformanceNow,
		Deadline: notifyConformanceNow.Add(time.Minute), UpdatedAt: notifyConformanceNow,
		Push: &PushRecord{Status: PushSent, Channel: "native", At: notifyConformanceNow},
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
		`UPDATE notifications SET consumers = '{not-json', push = '{not-json' WHERE tenant_id = $1`,
		tenant.String()); err != nil {
		db.Close()
		t.Fatalf("corrupt json: %v", err)
	}
	// Repair the consumers column so the second read reaches the push column.
	if _, err := db.Exec(ctx,
		`UPDATE notifications SET consumers = '[]' WHERE tenant_id = $1`, tenant.String()); err != nil {
		db.Close()
		t.Fatalf("repair consumers: %v", err)
	}
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("close tenant file: %v", err)
	}

	reopened := openSQLiteNotificationStore(t, controlPath)
	if _, err := NewPostgresStore(reopened).Get(ctx, tenant, id); err != nil {
		t.Fatalf("malformed push read = %v, want the row with a nil push", err)
	}
	// The malformed consumer array fails the read. Re-corrupt it in the same
	// file now that the store's handle is open.
	reopened.Close()
	db, err = sqliteadapter.Open(ctx, sqliteadapter.Config{Path: tenantPath})
	if err != nil {
		t.Fatalf("reopen tenant file: %v", err)
	}
	if _, err := db.Exec(ctx,
		`UPDATE notifications SET consumers = '{not-json' WHERE tenant_id = $1`, tenant.String()); err != nil {
		db.Close()
		t.Fatalf("corrupt consumers: %v", err)
	}
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("close tenant file: %v", err)
	}
	last := openSQLiteNotificationStore(t, controlPath)
	if _, err := NewPostgresStore(last).Get(ctx, tenant, id); err == nil {
		t.Fatal("malformed consumers read succeeded; want a decode error")
	}
}

// TestSQLiteNotificationGlobalScansAcrossTenantFiles proves the two global
// operator reads keep PostgreSQL's semantics on the multi-file layout: GetAny
// resolves a notification id in any tenant file, and ListDue merges each file
// by deadline before applying the global limit.
func TestSQLiteNotificationGlobalScansAcrossTenantFiles(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteNotificationStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenantA, tenantB := uuid.New(), uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "notify-global-"+tenant.String()[:8]); err != nil {
			t.Fatalf("create tenant %s: %v", tenant, err)
		}
	}
	now := notifyConformanceNow
	earlyID, lateID := uuid.New(), uuid.New()
	writer := NewPostgresStore(st)
	for _, row := range []Notification{
		{
			NotificationID: earlyID.String(), TenantID: tenantA.String(), SessionID: sessionA.String(),
			Text: "early", Status: StatusDelivered, CreatedAt: now.Add(-3 * time.Hour),
			Deadline: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-3 * time.Hour),
		},
		{
			NotificationID: lateID.String(), TenantID: tenantB.String(), SessionID: sessionB.String(),
			Text: "late", Status: StatusDelivered, CreatedAt: now.Add(-2 * time.Hour),
			Deadline: now.Add(-time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
		},
	} {
		if _, created, err := writer.Create(ctx, row); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", row.NotificationID, created, err)
		}
	}
	if got, err := writer.GetAny(ctx, earlyID); err != nil || got.TenantID != tenantA.String() {
		t.Fatalf("get any early = %+v err=%v", got, err)
	}
	if got, err := writer.GetAny(ctx, lateID); err != nil || got.TenantID != tenantB.String() {
		t.Fatalf("get any late = %+v err=%v", got, err)
	}
	due, err := writer.ListDue(ctx, now, 10)
	if err != nil {
		t.Fatalf("list due: %v", err)
	}
	if len(due) != 2 || due[0].NotificationID != earlyID.String() || due[1].NotificationID != lateID.String() {
		t.Fatalf("merged due rows = %+v, want [%s %s]", due, earlyID, lateID)
	}
	limited, err := writer.ListDue(ctx, now, 1)
	if err != nil || len(limited) != 1 || limited[0].NotificationID != earlyID.String() {
		t.Fatalf("merged due limit 1 = %+v err=%v", limited, err)
	}
}
