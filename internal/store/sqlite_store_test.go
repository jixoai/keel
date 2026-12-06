//go:build sqlite

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func openSQLiteTestStore(t *testing.T, path string) *Store {
	t.Helper()
	st, err := Open(context.Background(), Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func mustCreateSQLiteScope(t *testing.T, st *Store) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "sqlite-test"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return tenant, session
}

// TestSQLiteListInitializedTenantIDs pins the catalog seam the kernel's global
// claim fans out over: a registered tenant without a file is not listed, and
// listing never opens (initializes) an unused tenant.
func TestSQLiteListInitializedTenantIDs(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "catalog.db"))

	unused, used := uuid.New(), uuid.New()
	for _, tenantID := range []uuid.UUID{unused, used} {
		if created, err := st.CreateTenantReport(ctx, tenantID, "catalog-"+tenantID.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tenantID, created, err)
		}
	}
	ids, err := st.ListInitializedTenantIDs(ctx)
	if err != nil || len(ids) != 0 {
		t.Fatalf("before first use ids=%v err=%v, want none", ids, err)
	}
	if err := st.CreateSession(ctx, used, uuid.New()); err != nil {
		t.Fatalf("create session: %v", err)
	}
	ids, err = st.ListInitializedTenantIDs(ctx)
	if err != nil || len(ids) != 1 || ids[0] != used {
		t.Fatalf("after first use ids=%v err=%v, want [%s]", ids, err, used)
	}
}

func sqliteBackendOf(t *testing.T, st *Store) *sqliteBackend {
	t.Helper()
	b, ok := st.sqlite.(*sqliteBackend)
	if !ok || b == nil {
		t.Fatalf("store is not a SQLite backend: %T", st.sqlite)
	}
	return b
}

func TestSQLiteBackendSelection(t *testing.T) {
	success := []struct {
		name string
		cfg  Config
	}{
		{"explicit sqlite with bare path", Config{Backend: BackendSQLite, DSN: filepath.Join(t.TempDir(), "explicit.db")}},
		{"inferred sqlite", Config{DSN: "sqlite:" + filepath.Join(t.TempDir(), "inferred.db")}},
	}
	for _, tc := range success {
		t.Run(tc.name, func(t *testing.T) {
			st, err := Open(context.Background(), tc.cfg)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer st.Close()
			if st.backend != BackendSQLite || st.sqlite == nil {
				t.Fatalf("backend = %q sqlite=%v, want sqlite", st.backend, st.sqlite != nil)
			}
			if st.PoolForTest() != nil {
				t.Fatal("Pool() must be nil in SQLite mode")
			}
		})
	}

	failures := []struct {
		name string
		cfg  Config
	}{
		{"unknown backend", Config{Backend: Backend("mysql"), DSN: filepath.Join(t.TempDir(), "unknown.db")}},
		{"missing backend and dsn", Config{}},
		{"sqlite backend with postgres dsn", Config{Backend: BackendSQLite, DSN: "postgres://localhost/keel"}},
		{"sqlite backend rejects non-sqlite scheme", Config{Backend: BackendSQLite, DSN: "mysql:keel"}},
		{"postgres backend with sqlite dsn", Config{Backend: BackendPostgres, DSN: "sqlite:" + filepath.Join(t.TempDir(), "mismatch.db")}},
		{"uninferable dsn", Config{DSN: "mysql://localhost/keel"}},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Open(context.Background(), tc.cfg)
			if !errors.Is(err, ErrBackendUnsupported) {
				t.Fatalf("Open = %v, want ErrBackendUnsupported", err)
			}
			msg := err.Error()
			if !strings.Contains(msg, "postgres") || !strings.Contains(msg, "sqlite") {
				t.Fatalf("error must name both supported backends, got %q", msg)
			}
		})
	}
}

// TestSQLiteControlDBIsTheControlFile pins the control-handle accessor: it
// reports the SQLite dialect and serves control tables (tenants/catalog), not
// a tenant file (sessions/events), while Pool() stays nil.
func TestSQLiteControlDBIsTheControlFile(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	if st.Backend() != BackendSQLite {
		t.Fatalf("Backend() = %q, want sqlite", st.Backend())
	}
	if st.PoolForTest() != nil {
		t.Fatal("Pool() must stay nil in SQLite mode")
	}
	control := st.ControlDB()
	if control == nil {
		t.Fatal("ControlDB() returned nil")
	}
	var tables int64
	if err := control.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('tenants', 'tenant_databases', 'runtime_instances', 'handoffs')`).
		Scan(&tables); err != nil {
		t.Fatalf("control query: %v", err)
	}
	if tables != 4 {
		t.Fatalf("control database has %d of the expected control tables, want 4", tables)
	}
	var sessions int64
	err := control.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'sessions'`).Scan(&sessions)
	if err != nil {
		t.Fatalf("control handle must answer sqlite_schema queries: %v", err)
	}
	if sessions != 0 {
		t.Fatal("control database carries a tenant-file sessions table")
	}
}

func TestSQLiteFileLifecycleAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "keel.db")
	st := openSQLiteTestStore(t, path)

	tenant, session := uuid.New(), uuid.New()
	tenantPath := filepath.Join(path+".tenants", tenant.String()+".db")
	created, err := st.CreateTenantReport(ctx, tenant, "durable")
	if err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if _, err := os.Stat(tenantPath); !os.IsNotExist(err) {
		t.Fatalf("tenant file %s exists before first tenant use (stat error %v)", tenantPath, err)
	}
	if created, err := st.CreateTenantReport(ctx, tenant, "durable"); err != nil || created {
		t.Fatalf("repeat create tenant: created=%v err=%v", created, err)
	}
	record, found, err := st.GetTenant(ctx, tenant)
	if err != nil || !found {
		t.Fatalf("get tenant: found=%v err=%v", found, err)
	}
	if record.Name != "durable" || record.Quota.Streams != 20 || record.TenantID != tenant {
		t.Fatalf("tenant record = %+v", record)
	}
	if exists, err := st.TenantExists(ctx, tenant); err != nil || !exists {
		t.Fatalf("tenant exists: %v %v", exists, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if info, err := os.Stat(tenantPath); err != nil || info.Size() == 0 {
		t.Fatalf("tenant file after first use: info=%v err=%v", info, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("idempotent create session: %v", err)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, session)
	if err != nil {
		t.Fatalf("session ownership: %v", err)
	}
	if ownership.TenantID != tenant || ownership.SessionID != session || ownership.BotID != "" {
		t.Fatalf("ownership = %+v", ownership)
	}

	seq1, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "one"})
	if err != nil || seq1 != 1 {
		t.Fatalf("append event 1: seq=%d err=%v", seq1, err)
	}
	seq2, inserted, err := st.AppendEventDedup(ctx, tenant, session, "assistant.message", map[string]string{"text": "two"}, "k1")
	if err != nil || !inserted || seq2 != 2 {
		t.Fatalf("append event 2: seq=%d inserted=%v err=%v", seq2, inserted, err)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, session); err != nil || latest != 2 {
		t.Fatalf("latest seq = %d err=%v", latest, err)
	}
	checkpoint := CheckpointRecord{
		UptoSeq: 2, KeptFromSeq: 1, Summary: "summary", TokensBefore: 10, TokensAfter: 4,
		PolicyVersion: "v1", RequestID: "req-restart",
	}
	if err := st.SaveCheckpoint(ctx, tenant, session, checkpoint); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	taskID := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		Title: "restart card", Status: "open", Origin: "session",
		OriginSeq: 1, CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatalf("upsert task card: %v", err)
	}
	st.Close()

	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("database file after close: info=%v err=%v", info, err)
	}

	reopened := openSQLiteTestStore(t, path)
	if n := sqliteBackendOf(t, reopened).openTenantFiles(); n != 0 {
		t.Fatalf("reopened store opened %d tenant files before use, want 0", n)
	}
	if err := reopened.CheckReady(ctx); err != nil {
		t.Fatalf("ready after restart: %v", err)
	}
	if n := sqliteBackendOf(t, reopened).openTenantFiles(); n != 0 {
		t.Fatalf("readiness opened %d tenant files, want 0", n)
	}
	if record, found, err := reopened.GetTenant(ctx, tenant); err != nil || !found || record.Name != "durable" {
		t.Fatalf("tenant after restart: found=%v err=%v", found, err)
	}
	if ownership, err := reopened.GetSessionOwnership(ctx, tenant, session); err != nil || ownership.SessionID != session {
		t.Fatalf("ownership after restart: %+v err=%v", ownership, err)
	}
	events, err := reopened.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("events after restart: n=%d err=%v", len(events), err)
	}
	if latest, err := reopened.LatestEventSeq(ctx, tenant, session); err != nil || latest != 2 {
		t.Fatalf("latest seq after restart: %d %v", latest, err)
	}
	cp, found, err := reopened.LoadCheckpoint(ctx, tenant, session)
	if err != nil || !found || cp.UptoSeq != 2 || cp.Summary != "summary" || cp.KeptFromSeq != 1 {
		t.Fatalf("checkpoint after restart: %+v found=%v err=%v", cp, found, err)
	}
	if cp, found, err := reopened.CheckpointByRequest(ctx, tenant, session, "req-restart"); err != nil || !found || cp.UptoSeq != 2 {
		t.Fatalf("checkpoint by request after restart: %+v found=%v err=%v", cp, found, err)
	}
	cards, err := reopened.ListTaskCardRows(ctx, tenant, &session, nil, "")
	if err != nil || len(cards) != 1 || cards[0].TaskID != taskID || cards[0].Title != "restart card" {
		t.Fatalf("task cards after restart: %+v err=%v", cards, err)
	}
	reopened.Close()

	third := openSQLiteTestStore(t, path)
	if events, err := third.LoadEvents(ctx, tenant, session, 0, 10); err != nil || len(events) != 2 {
		t.Fatalf("third open duplicated or lost events: n=%d err=%v", len(events), err)
	}
}

func TestSQLiteControlTenantSplitAndReadiness(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	tenantDir := filepath.Join(dir, "tenant-files")
	cfg := Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath, SQLiteTenantDir: tenantDir}
	st, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(st.Close)

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if created, err := st.CreateTenantReport(ctx, tenant, "split-"+tenant.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tenant, created, err)
		}
	}
	if _, err := os.Stat(controlPath); err != nil {
		t.Fatalf("control database: %v", err)
	}
	if entries, err := os.ReadDir(tenantDir); err != nil || len(entries) != 0 {
		t.Fatalf("tenant directory before first use: entries=%v err=%v (tenant files must be lazy)", entries, err)
	}

	sessionA := uuid.New()
	if err := st.CreateSession(ctx, tenantA, sessionA); err != nil {
		t.Fatal(err)
	}
	pathA := filepath.Join(tenantDir, tenantA.String()+".db")
	pathB := filepath.Join(tenantDir, tenantB.String()+".db")
	if info, err := os.Stat(pathA); err != nil || info.Size() == 0 {
		t.Fatalf("tenant A file: info=%v err=%v", info, err)
	}
	if _, err := os.Stat(pathB); !os.IsNotExist(err) {
		t.Fatalf("tenant B file exists before any B use (stat error %v)", err)
	}
	if _, err := st.AppendEvent(ctx, tenantA, sessionA, "user.message", map[string]string{"text": "A"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCheckpoint(ctx, tenantA, sessionA, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "A summary", RequestID: "A-req",
	}); err != nil {
		t.Fatal(err)
	}
	taskID := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenantA, SessionID: sessionA, TaskID: taskID,
		Title: "A task", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenantB, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pathB); err != nil {
		t.Fatalf("tenant B file after use: %v", err)
	}

	// The control file must not contain tenant data, and the tenant file must
	// not contain the tenant registry.
	controlTables := sqliteTableSet(t, controlPath)
	for _, want := range []string{"tenants", "tenant_databases"} {
		if !controlTables[want] {
			t.Fatalf("control database missing %s: %v", want, controlTables)
		}
	}
	if controlTables["sessions"] || controlTables["events"] || controlTables["task_cards"] {
		t.Fatalf("control database contains tenant tables: %v", controlTables)
	}
	tenantTables := sqliteTableSet(t, pathA)
	for _, want := range []string{"tenant_meta", "sessions", "events", "checkpoints", "checkpoint_requests", "submissions", "task_cards", "runs"} {
		if !tenantTables[want] {
			t.Fatalf("tenant A database missing %s: %v", want, tenantTables)
		}
	}
	if tenantTables["tenants"] || tenantTables["tenant_databases"] {
		t.Fatalf("tenant A database contains control tables: %v", tenantTables)
	}
	if got := sqliteCount(t, pathA, "events"); got != 1 {
		t.Fatalf("tenant A events = %d, want 1", got)
	}
	if got := sqliteCount(t, pathA, "checkpoints"); got != 1 {
		t.Fatalf("tenant A checkpoints = %d, want 1", got)
	}
	if got := sqliteCount(t, pathA, "task_cards"); got != 1 {
		t.Fatalf("tenant A task cards = %d, want 1", got)
	}
	if got := sqliteCount(t, pathB, "events"); got != 0 {
		t.Fatalf("tenant B events = %d, want 0 (cross-file leak)", got)
	}
	if meta := sqliteTenantMeta(t, pathA); meta != tenantA.String() {
		t.Fatalf("tenant A tenant_meta = %q, want %q", meta, tenantA)
	}
	if meta := sqliteTenantMeta(t, pathB); meta != tenantB.String() {
		t.Fatalf("tenant B tenant_meta = %q, want %q", meta, tenantB)
	}

	// Readiness after restart must not open any tenant file: control only.
	st.Close()
	reopened, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	if n := sqliteBackendOf(t, reopened).openTenantFiles(); n != 0 {
		t.Fatalf("reopened store opened %d tenant files at boot, want 0", n)
	}
	if err := reopened.CheckReady(ctx); err != nil {
		t.Fatalf("control-only readiness: %v", err)
	}
	if n := sqliteBackendOf(t, reopened).openTenantFiles(); n != 0 {
		t.Fatalf("readiness opened %d tenant files, want 0", n)
	}
	if events, err := reopened.LoadEvents(ctx, tenantA, sessionA, 0, 10); err != nil || len(events) != 1 {
		t.Fatalf("tenant A events after reopen: n=%d err=%v", len(events), err)
	}

	// An unprovisioned tenant is refused instead of silently creating a file.
	unknown := uuid.New()
	if err := reopened.CreateSession(ctx, unknown, uuid.New()); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant session = %v, want ErrNoTenant", err)
	}
	if _, err := os.Stat(filepath.Join(tenantDir, unknown.String()+".db")); !os.IsNotExist(err) {
		t.Fatalf("unknown tenant created a file (stat error %v)", err)
	}

	// A missing initialized tenant file is data loss, not a fresh database:
	// readiness still passes (control only), but the tenant read is refused and
	// no empty replacement is created.
	reopened.Close()
	if err := os.Remove(pathA); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(ctx, cfg)
	if err != nil {
		t.Fatalf("reopen after tenant file removal: %v", err)
	}
	t.Cleanup(reopened.Close)
	if err := reopened.CheckReady(ctx); err != nil {
		t.Fatalf("readiness must depend only on control: %v", err)
	}
	if _, err := reopened.LoadEvents(ctx, tenantA, sessionA, 0, 10); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing tenant file = %v, want a missing-file refusal", err)
	}
	if _, err := os.Stat(pathA); !os.IsNotExist(err) {
		t.Fatalf("missing tenant file was silently recreated (stat error %v)", err)
	}
}

func TestSQLiteTenantDBLRU(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	config := Config{
		Backend:                 BackendSQLite,
		DSN:                     "sqlite:" + controlPath,
		SQLiteTenantDir:         filepath.Join(dir, "tenant-files"),
		SQLiteMaxOpenTenants:    1,
		SQLiteTenantIdleTimeout: 40 * time.Millisecond,
	}
	st, err := Open(ctx, config)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(st.Close)
	backend := sqliteBackendOf(t, st)
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "lru-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateSession(ctx, tenantA, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files = %d, want 1", n)
	}
	if err := st.CreateSession(ctx, tenantB, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files after cap = %d, want 1 (LRU evicts A)", n)
	}
	// Touching A reopens it and evicts B; the data is still durable.
	if err := st.CreateSession(ctx, tenantA, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files after touch = %d, want 1", n)
	}
	// The idle janitor closes the remaining handle.
	deadline := time.Now().Add(3 * time.Second)
	for backend.openTenantFiles() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := backend.openTenantFiles(); n != 0 {
		t.Fatalf("open tenant files after idle = %d, want 0", n)
	}
}

func sqliteTableSet(t *testing.T, path string) map[string]bool {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func sqliteCount(t *testing.T, path, table string) int64 {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int64
	if err := db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s`, table)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func sqliteTenantMeta(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tenant string
	if err := db.QueryRow(`SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	return tenant
}

func TestSQLiteTenantIsolation(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "isolation.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenantB, "tenant-b"); err != nil || !created {
		t.Fatalf("create tenant b: %v %v", created, err)
	}

	if _, err := st.AppendEvent(ctx, tenantA, sessionA, "user.message", map[string]string{"text": "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCheckpoint(ctx, tenantA, sessionA, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "tenant-a-summary", RequestID: "a-req",
	}); err != nil {
		t.Fatal(err)
	}
	sharedTask := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenantA, SessionID: sessionA, TaskID: sharedTask,
		Title: "A card", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenantA, SessionID: sessionA, SubmissionID: uuid.New(), RequestID: "a-sub",
	}); err != nil {
		t.Fatal(err)
	}

	// Cross-tenant reads: not found / empty.
	if _, err := st.GetSessionOwnership(ctx, tenantB, sessionA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign ownership = %v, want ErrNotFound", err)
	}
	if events, err := st.LoadEvents(ctx, tenantB, sessionA, 0, 10); err != nil || len(events) != 0 {
		t.Fatalf("foreign events = %d err=%v, want none", len(events), err)
	}
	if seq, err := st.LatestEventSeq(ctx, tenantB, sessionA); err != nil || seq != 0 {
		t.Fatalf("foreign latest seq = %d err=%v, want 0", seq, err)
	}
	if cp, found, err := st.LoadCheckpoint(ctx, tenantB, sessionA); err != nil || found {
		t.Fatalf("foreign checkpoint = %+v found=%v err=%v", cp, found, err)
	}
	if cp, found, err := st.CheckpointByRequest(ctx, tenantB, sessionA, "a-req"); err != nil || found {
		t.Fatalf("foreign checkpoint request = %+v found=%v err=%v", cp, found, err)
	}
	if cards, err := st.ListTaskCardRows(ctx, tenantB, &sessionA, nil, ""); err != nil || len(cards) != 0 {
		t.Fatalf("foreign cards = %d err=%v", len(cards), err)
	}
	if _, err := st.GetTaskCardRow(ctx, tenantB, sessionA, sharedTask); !errors.Is(err, ErrTaskCardNotFound) {
		t.Fatalf("foreign card = %v, want ErrTaskCardNotFound", err)
	}
	if subs, err := st.ListSubmissions(ctx, tenantB, sessionA); err != nil || len(subs) != 0 {
		t.Fatalf("foreign submissions = %d err=%v", len(subs), err)
	}

	// Cross-tenant writes: an append names a session this tenant does not own.
	if _, err := st.AppendEvent(ctx, tenantB, sessionA, "user.message", map[string]string{"text": "intruder"}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("foreign append = %v, want ErrNoSession", err)
	}
	// A card with the same task id becomes tenant B's own row; tenant A's row is
	// untouched.
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenantB, SessionID: sessionA, TaskID: sharedTask,
		Title: "B card", Status: "done", Origin: "session", CreatedSeq: 2, UpdatedSeq: 2,
	}); err != nil {
		t.Fatal(err)
	}
	aCard, err := st.GetTaskCardRow(ctx, tenantA, sessionA, sharedTask)
	if err != nil || aCard.Title != "A card" || aCard.Status != "open" {
		t.Fatalf("tenant A card was changed by tenant B: %+v err=%v", aCard, err)
	}
	bCard, err := st.GetTaskCardRow(ctx, tenantB, sessionA, sharedTask)
	if err != nil || bCard.Title != "B card" {
		t.Fatalf("tenant B card = %+v err=%v", bCard, err)
	}
	// Tenant B's checkpoint with the same session id is its own row, not tenant
	// A's projection.
	if err := st.SaveCheckpoint(ctx, tenantB, sessionA, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "tenant-b-summary",
	}); err != nil {
		t.Fatal(err)
	}
	aCP, found, err := st.LoadCheckpoint(ctx, tenantA, sessionA)
	if err != nil || !found || aCP.Summary != "tenant-a-summary" {
		t.Fatalf("tenant A checkpoint changed: %+v found=%v err=%v", aCP, found, err)
	}
	events, err := st.LoadEvents(ctx, tenantA, sessionA, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("tenant A events = %d err=%v", len(events), err)
	}
}

func TestSQLiteEventAppendReadLatest(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "events.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	seq, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]any{"text": "one"})
	if err != nil || seq != 1 {
		t.Fatalf("append 1: %d %v", seq, err)
	}
	seq, inserted, err := st.AppendEventDedup(ctx, tenant, session, "tool.result", map[string]any{"text": "two"}, "dedupe-1")
	if err != nil || !inserted || seq != 2 {
		t.Fatalf("append dedupe: %d %v %v", seq, inserted, err)
	}
	seq, inserted, err = st.AppendEventDedup(ctx, tenant, session, "tool.result", map[string]any{"text": "ignored"}, "dedupe-1")
	if err != nil || inserted || seq != 2 {
		t.Fatalf("dedupe replay: %d %v %v", seq, inserted, err)
	}
	seq, err = st.AppendEvent(ctx, tenant, session, "assistant.message", map[string]any{"text": "three"})
	if err != nil || seq != 3 {
		t.Fatalf("append 3: %d %v", seq, err)
	}
	events, err := st.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("load events = %d %v", len(events), err)
	}
	if events[0].Seq != 1 || events[2].Seq != 3 || events[2].Kind != "assistant.message" {
		t.Fatalf("events = %+v", events)
	}
	var payload map[string]string
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil || payload["text"] != "one" {
		t.Fatalf("payload = %s err=%v", events[0].Payload, err)
	}
	after, err := st.LoadEvents(ctx, tenant, session, 1, 10)
	if err != nil || len(after) != 2 || after[0].Seq != 2 {
		t.Fatalf("after seq 1: %+v err=%v", after, err)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, session); err != nil || latest != 3 {
		t.Fatalf("latest = %d %v", latest, err)
	}

	otherSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, otherSession); err != nil {
		t.Fatal(err)
	}
	seq, err = st.AppendEvent(ctx, tenant, otherSession, "user.message", map[string]any{"text": "independent"})
	if err != nil || seq != 1 {
		t.Fatalf("second session seq = %d err=%v", seq, err)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, otherSession); err != nil || latest != 1 {
		t.Fatalf("second session latest = %d %v", latest, err)
	}
	if _, err := st.AppendEvent(ctx, tenant, uuid.New(), "user.message", map[string]any{}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("append to missing session = %v, want ErrNoSession", err)
	}
}

func TestSQLiteCheckpointAndTaskCard(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "checkpoint.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	rec := CheckpointRecord{
		UptoSeq: 5, KeptFromSeq: 3, Summary: "first", TokensBefore: 100, TokensAfter: 40,
		PolicyVersion: "policy-1", RequestID: "req-1",
	}
	if err := st.SaveCheckpoint(ctx, tenant, session, rec); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	cp, found, err := st.LoadCheckpoint(ctx, tenant, session)
	if err != nil || !found {
		t.Fatalf("load checkpoint: %+v %v %v", cp, found, err)
	}
	if cp.UptoSeq != 5 || cp.KeptFromSeq != 3 || cp.Summary != "first" || cp.TokensBefore != 100 || cp.PolicyVersion != "policy-1" {
		t.Fatalf("checkpoint = %+v", cp)
	}
	if cp.RequestID != "req-1" || cp.SummaryHash == "" {
		t.Fatalf("checkpoint identity = %+v", cp)
	}
	if byReq, found, err := st.CheckpointByRequest(ctx, tenant, session, "req-1"); err != nil || !found || byReq.UptoSeq != 5 {
		t.Fatalf("checkpoint by request = %+v %v %v", byReq, found, err)
	}

	// A replay of the same seq updates the summary but keeps the retained tail.
	if err := st.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 5, KeptFromSeq: 0, Summary: "second", PolicyVersion: "policy-2", RequestID: "req-1",
	}); err != nil {
		t.Fatalf("replay checkpoint: %v", err)
	}
	cp, found, err = st.LoadCheckpoint(ctx, tenant, session)
	if err != nil || !found || cp.Summary != "second" || cp.KeptFromSeq != 3 || cp.PolicyVersion != "policy-2" {
		t.Fatalf("replayed checkpoint = %+v found=%v err=%v", cp, found, err)
	}
	// The same requestId cannot move to a different seq.
	if err := st.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 6, KeptFromSeq: 1, Summary: "third", RequestID: "req-1",
	}); err == nil {
		t.Fatal("requestId reused for another checkpoint was accepted")
	}
	if cp, found, err := st.LoadCheckpoint(ctx, tenant, session); err != nil || !found || cp.UptoSeq != 5 {
		t.Fatalf("failed request moved the checkpoint: %+v found=%v err=%v", cp, found, err)
	}

	taskID := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		Title: "v1", Status: "open", Origin: "session",
		OriginSeq: 1, CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		Title: "v2", Status: "done", Origin: "session",
		OriginSeq: 2, CreatedSeq: 1, UpdatedSeq: 2, ClosedSeq: 2,
	}); err != nil {
		t.Fatal(err)
	}
	// An older event must not roll the projection back.
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		Title: "stale", Status: "open", Origin: "session",
		OriginSeq: 1, CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	card, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if card.Title != "v2" || card.Status != "done" || card.UpdatedSeq != 2 || card.ClosedSeq != 2 {
		t.Fatalf("card after stale upsert = %+v", card)
	}
	cards, err := st.ListTaskCardRows(ctx, tenant, &session, nil, "")
	if err != nil || len(cards) != 1 {
		t.Fatalf("list cards = %d %v", len(cards), err)
	}
	done, err := st.ListTaskCardRows(ctx, tenant, &session, nil, "done")
	if err != nil || len(done) != 1 {
		t.Fatalf("list done cards = %d %v", len(done), err)
	}
	open, err := st.ListTaskCardRows(ctx, tenant, &session, nil, "open")
	if err != nil || len(open) != 0 {
		t.Fatalf("list open cards = %d %v", len(open), err)
	}
	ordered, err := st.ListTaskCardRowsInCreationOrder(ctx, tenant, session, 10)
	if err != nil || len(ordered) != 1 || ordered[0].TaskID != taskID {
		t.Fatalf("creation order = %+v err=%v", ordered, err)
	}
	byID, err := st.GetTaskCardRowByID(ctx, tenant, taskID)
	if err != nil || byID.SessionID != session {
		t.Fatalf("get by id = %+v err=%v", byID, err)
	}

	// A child card in another session is still visible through the tenant-wide
	// parent filter.
	childSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, childSession); err != nil {
		t.Fatal(err)
	}
	parentID := taskID
	childID := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: childSession, TaskID: childID, ParentTaskID: &parentID,
		Title: "child", Status: "open", Origin: "session", CreatedSeq: 3, UpdatedSeq: 3,
	}); err != nil {
		t.Fatal(err)
	}
	children, err := st.ListTaskCardRows(ctx, tenant, nil, &parentID, "")
	if err != nil || len(children) != 1 || children[0].TaskID != childID {
		t.Fatalf("children = %+v err=%v", children, err)
	}
}

func TestSQLiteSubmissionRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "submissions.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	submissionID := uuid.New()
	entry := int64(7)
	row, created, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenant, SessionID: session, SubmissionID: submissionID, RequestID: "req-sub",
		Type: "input", Status: "queued", EntryID: &entry,
		Detail: json.RawMessage(`{"answer":"yes"}`),
	})
	if err != nil || !created {
		t.Fatalf("create submission: created=%v err=%v", created, err)
	}
	if row.SubmissionID != submissionID || row.RequestID != "req-sub" || row.Type != "input" || row.EntryID == nil || *row.EntryID != 7 {
		t.Fatalf("submission = %+v", row)
	}
	replay, created, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenant, SessionID: session, SubmissionID: uuid.New(), RequestID: "req-sub",
	})
	if err != nil || created || replay.SubmissionID != submissionID {
		t.Fatalf("replay = %+v created=%v err=%v", replay, created, err)
	}
	byReq, err := st.GetSubmissionByRequest(ctx, tenant, session, "req-sub")
	if err != nil || byReq.SubmissionID != submissionID {
		t.Fatalf("by request = %+v err=%v", byReq, err)
	}
	subs, err := st.ListSubmissions(ctx, tenant, session)
	if err != nil || len(subs) != 1 {
		t.Fatalf("list submissions = %d err=%v", len(subs), err)
	}
	// The same requestId in another session is an independent submission.
	other := uuid.New()
	if err := st.CreateSession(ctx, tenant, other); err != nil {
		t.Fatal(err)
	}
	if _, created, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenant, SessionID: other, SubmissionID: uuid.New(), RequestID: "req-sub",
	}); err != nil || !created {
		t.Fatalf("same requestId in another session: created=%v err=%v", created, err)
	}
	if subs, err := st.ListSubmissions(ctx, tenant, session); err != nil || len(subs) != 1 {
		t.Fatalf("first session submissions = %d err=%v", len(subs), err)
	}
}

func TestSQLiteUnsupportedFailsClosed(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "unsupported.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	assertUnsupported := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s = %v, want ErrUnsupported", name, err)
		}
	}

	// Run/queue/lease, blob, durable-task and the parity-slice product surfaces
	// (supervisor counters, checkpoint pruning, session info, AddRefTx with a
	// caller transaction) are supported now. The deliberate refusals are
	// engine-level: RLS bypass, NOTIFY and cross-process leases.
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("EnqueueRun = %v, want supported", err)
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 1 {
		t.Fatalf("CountPendingRuns = %d, %v; want supported count 1", pending, err)
	}
	if count, err := st.ResumeAttemptCount(ctx, tenant, session); err != nil || count != 0 {
		t.Fatalf("ResumeAttemptCount = %d, %v; want the event-JSON counter", count, err)
	}
	// AddRefTx needs the caller's transaction; a nil handle is still a typed
	// refusal, and the real savepoint path is covered by its own test.
	if err := st.AddRefTx(ctx, nil, tenant, uuid.New(), session, 1); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("AddRefTx nil tx = %v, want ErrUnsupported", err)
	}
	if quota, err := st.GetTenantQuota(ctx, tenant); err != nil || quota.Streams != 20 {
		t.Fatalf("GetTenantQuota = %+v, %v; want the provisioned default quota", quota, err)
	}
	// The soft delete is implemented on the tenant file now.
	if found, err := st.ArchiveSession(ctx, tenant, session); err != nil || !found {
		t.Fatalf("ArchiveSession = %v err=%v, want true", found, err)
	}
	// Tenant listing is implemented on the control file now.
	if tenants, err := st.ListTenants(ctx); err != nil || len(tenants) != 1 ||
		tenants[0].TenantID != tenant || tenants[0].Name != "sqlite-test" {
		t.Fatalf("ListTenants = %+v err=%v, want the provisioned tenant", tenants, err)
	}
	if pruned, err := st.PruneCheckpoints(ctx, tenant, session, 1, time.Hour); err != nil || pruned != 0 {
		t.Fatalf("PruneCheckpoints = %d, %v; want the tenant-file prune (no rows)", pruned, err)
	}
	// Identity writes are implemented on SQLite now; an unknown bot is a
	// not-found, not the unported-domain refusal.
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: uuid.New(), BotID: "bot",
		AccountID: uuid.New(), CreatedByAccountID: uuid.New(),
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CreateOwnedSession = %v, want ErrNotFound for an unknown bot", err)
	}
	// The tenant configuration document is implemented on SQLite (control
	// schema v3): a fresh tenant reads the empty document, not a refusal.
	if record, err := st.GetTenantConfig(ctx, tenant); err != nil || string(record.Config) != "{}" {
		t.Fatalf("GetTenantConfig = %+v, %v; want the empty tenant document", record, err)
	}
	if info, err := st.GetSessionInfo(ctx, tenant, session); err != nil || info.SessionID != session {
		t.Fatalf("GetSessionInfo = %+v, %v; want the tenant-file projection", info, err)
	}
	// The product submission ledger is implemented on the tenant file now.
	submissionID := uuid.New()
	if sub, created, err := st.Submit(ctx, tenant, "request", session, submissionID); err != nil || !created || sub.ID != submissionID {
		t.Fatalf("Submit = %+v created=%v err=%v", sub, created, err)
	}
	if err := st.SetSubmissionStatus(ctx, tenant, session, "request", "committed", 2); err != nil {
		t.Fatalf("SetSubmissionStatus = %v", err)
	}
	if sub, found, err := st.SubmissionOf(ctx, tenant, session, "request"); err != nil || !found || sub.Status != "committed" || sub.Seq == nil || *sub.Seq != 2 {
		t.Fatalf("SubmissionOf = %+v found=%v err=%v", sub, found, err)
	}
	assertUnsupported("ApplyRLS", st.ApplyRLS(ctx))
	if err := st.TenantScoped(ctx, tenant, func(TenantTx) error { return nil }); err != nil {
		t.Fatalf("TenantScoped = %v, want supported", err)
	}
	if err := st.OperatorScoped(ctx, func(TenantTx) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("OperatorScoped = %v, want ErrUnsupported", err)
	}
	// The MCP OAuth refresh lock is supported on SQLite as an in-process FIFO
	// (single-process profile); cross-process leases stay false.
	if err := st.WithMCPOAuthRefreshLock(ctx, tenant, "server", time.Second, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("WithMCPOAuthRefreshLock = %v, want supported", err)
	}
	if st.PoolForTest() != nil {
		t.Fatal("PoolForTest() must be nil for SQLite")
	}
	if err := st.RequirePostgres(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("RequirePostgres() = %v, want ErrUnsupported", err)
	}
	if st.RLSEnabled() {
		t.Fatal("RLSEnabled() must be false for SQLite")
	}
	caps := st.pool.Capabilities()
	if !caps.Durable || !caps.Migrations || caps.RowLevelSecurity || caps.CrossProcessLeases || caps.ListenNotify {
		t.Fatalf("SQLite capabilities = %+v", caps)
	}
	if err := st.CheckReady(ctx); err != nil {
		t.Fatalf("check ready: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("idempotent migrate: %v", err)
	}
	// Supported operations still work after the refused ones.
	if _, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "still works"}); err != nil {
		t.Fatalf("append after refusals: %v", err)
	}
}

func TestSQLiteConcurrentEventAppends(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "concurrent.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	const writers = 24
	seqs := make(chan int64, writers)
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			seq, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]int{"n": i})
			if err != nil {
				errs <- err
				return
			}
			seqs <- seq
		}(i)
	}
	wg.Wait()
	close(seqs)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent append: %v", err)
	}
	seen := make(map[int64]bool, writers)
	for seq := range seqs {
		if seen[seq] {
			t.Fatalf("duplicate sequence %d", seq)
		}
		seen[seq] = true
	}
	if len(seen) != writers {
		t.Fatalf("sequences = %d, want %d", len(seen), writers)
	}
	for seq := int64(1); seq <= writers; seq++ {
		if !seen[seq] {
			t.Fatalf("missing sequence %d", seq)
		}
	}
	latest, err := st.LatestEventSeq(ctx, tenant, session)
	if err != nil || latest != writers {
		t.Fatalf("latest = %d err=%v, want %d", latest, err, writers)
	}
	events, err := st.LoadEvents(ctx, tenant, session, 0, 1000)
	if err != nil || len(events) != writers {
		t.Fatalf("events = %d err=%v", len(events), err)
	}
}

// TestSQLiteConcurrentColdAcquire pins the first-use race: several workers hit
// one tenant file before it has ever been opened. tenant_meta pinning must be
// idempotent (INSERT ... ON CONFLICT then compare), not SELECT-then-INSERT,
// otherwise one worker sees ErrConflict on CreateSession/AppendEvent.
func TestSQLiteConcurrentColdAcquire(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, Config{
		Backend:         BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(dir, "control.db"),
		SQLiteTenantDir: filepath.Join(dir, "tenant-files"),
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(st.Close)

	const (
		tenants = 12
		workers = 8
	)
	ids := make([]uuid.UUID, tenants)
	for i := range ids {
		ids[i] = uuid.New()
		if created, err := st.CreateTenantReport(ctx, ids[i], fmt.Sprintf("cold-%d", i)); err != nil || !created {
			t.Fatalf("create tenant %d: created=%v err=%v", i, created, err)
		}
	}

	for i, tenant := range ids {
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				<-start
				session := uuid.New()
				if err := st.CreateSession(ctx, tenant, session); err != nil {
					errs <- fmt.Errorf("tenant %d worker %d create session: %w", i, w, err)
					return
				}
				if _, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]int{"worker": w}); err != nil {
					errs <- fmt.Errorf("tenant %d worker %d append: %w", i, w, err)
					return
				}
				if _, err := st.LatestEventSeq(ctx, tenant, session); err != nil {
					errs <- fmt.Errorf("tenant %d worker %d latest: %w", i, w, err)
				}
			}(w)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if t.Failed() {
			return
		}
	}
}

func tenantFilePath(controlPath string, tenantID uuid.UUID) string {
	return filepath.Join(controlPath+".tenants", tenantID.String()+".db")
}

func TestSQLiteInitializedTenantWithoutMetaRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "missing-meta"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatalf("close: %v", err)
	}

	tenantPath := tenantFilePath(controlPath, tenant)
	raw, err := sql.Open("sqlite", tenantPath)
	if err != nil {
		t.Fatal(err)
	}
	// Corruption simulation: tenant_meta is immutable by trigger, so a raw
	// operator must first remove its own guard (the runtime authorizer would
	// deny this outright).
	if _, err := raw.ExecContext(ctx,
		`DROP TRIGGER IF EXISTS keel_tenant_meta_insert;
		 DROP TRIGGER IF EXISTS keel_tenant_meta_update;
		 DROP TRIGGER IF EXISTS keel_tenant_meta_delete`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `DELETE FROM tenant_meta`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if _, err := reopened.LoadEvents(ctx, tenant, session, 0, 10); err == nil ||
		!strings.Contains(err.Error(), "tenant_meta") {
		t.Fatalf("initialized tenant without tenant_meta = %v, want refusal", err)
	}
}

func TestSQLiteEmptyInitializedTenantFileRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "empty-file"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	st.Close()
	tenantPath := tenantFilePath(controlPath, tenant)
	if err := os.Truncate(tenantPath, 0); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if _, err := reopened.LoadEvents(ctx, tenant, session, 0, 10); err == nil ||
		!strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty initialized tenant = %v, want refusal", err)
	}
	info, err := os.Stat(tenantPath)
	if err != nil || info.Size() != 0 {
		t.Fatalf("empty tenant file was modified: info=%v err=%v", info, err)
	}
}

func TestSQLiteMisCatalogedTenantFileRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "mis-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateSession(ctx, tenantA, uuid.New()); err != nil {
		t.Fatal(err)
	}
	st.Close()

	raw, err := sql.Open("sqlite", controlPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`DELETE FROM tenant_databases WHERE tenant_id = $1`, tenantA.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`UPDATE tenant_databases SET database_file = $1 WHERE tenant_id = $2`,
		tenantA.String()+".db", tenantB.String()); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + controlPath})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if err := reopened.CreateSession(ctx, tenantB, uuid.New()); err == nil ||
		!strings.Contains(err.Error(), "belongs to") {
		t.Fatalf("mis-cataloged tenant file = %v, want identity refusal", err)
	}
}

func TestSQLiteLRUBusyHandleNotEvictedAndSweepOnRelease(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, Config{
		Backend:                 BackendSQLite,
		DSN:                     "sqlite:" + filepath.Join(dir, "control.db"),
		SQLiteMaxOpenTenants:    1,
		SQLiteTenantIdleTimeout: time.Hour, // isolate capacity eviction from the janitor
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(st.Close)
	backend := sqliteBackendOf(t, st)
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "busy-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	if backend.tenants.template.MaxOpenConns != 2 {
		t.Fatalf("tenant MaxOpenConns = %d, want 2", backend.tenants.template.MaxOpenConns)
	}
	_, releaseA, err := backend.tenants.acquire(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	_, releaseB, err := backend.tenants.acquire(ctx, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	if n := backend.openTenantFiles(); n != 2 {
		t.Fatalf("open tenant files = %d, want 2 (both busy, cap 1 allows overage)", n)
	}
	releaseA()
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files after release = %d, want 1 (release sweep)", n)
	}
	releaseB()
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files after both releases = %d, want 1 (B remains idle)", n)
	}
}

func TestSQLiteEventObserverSeesCommittedKinds(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "observer.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	seen := make(chan string, 8)
	st.SetObserver(func(kind string) { seen <- kind })
	if _, _, err := st.AppendEventDedup(ctx, tenant, session, "user.message", map[string]string{"text": "one"}, "observer-key"); err != nil {
		t.Fatal(err)
	}
	select {
	case kind := <-seen:
		if kind != "user.message" {
			t.Fatalf("observed %q", kind)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("observer was not called for the committed SQLite event")
	}
	// A dedupe replay writes nothing and must not notify again.
	if _, inserted, err := st.AppendEventDedup(ctx, tenant, session, "user.message", map[string]string{"text": "one"}, "observer-key"); err != nil || inserted {
		t.Fatalf("dedupe replay: inserted=%v err=%v", inserted, err)
	}
	select {
	case kind := <-seen:
		t.Fatalf("dedupe replay notified %q", kind)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSQLiteCrossTenantSubmissionRead(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "cross-sub.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenantB, "cross-b"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenantA, SessionID: sessionA, SubmissionID: uuid.New(), RequestID: "a-only",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSubmissionByRequest(ctx, tenantB, sessionA, "a-only"); !errors.Is(err, ErrSubmissionNotFound) {
		t.Fatalf("foreign submission = %v, want ErrSubmissionNotFound", err)
	}
	if subs, err := st.ListSubmissions(ctx, tenantB, sessionA); err != nil || len(subs) != 0 {
		t.Fatalf("foreign submission list = %d err=%v", len(subs), err)
	}
}

func TestSQLiteCloseReportsNoCheckpointErrors(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "close.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "close"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatalf("close/checkpoint error: %v", err)
	}
}

// TestSQLiteWALCrashHelper is the child half of the WAL crash test. It commits
// an event and exits without Close, so the parent observes normal WAL recovery.
func TestSQLiteWALCrashHelper(t *testing.T) {
	dir := os.Getenv("KEEL_SQLITE_CRASH_DIR")
	if dir == "" {
		t.Skip("helper process only")
	}
	ctx := context.Background()
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + filepath.Join(dir, "control.db")})
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper open: %v\n", err)
		os.Exit(2)
	}
	tenant, err := uuid.Parse(os.Getenv("KEEL_SQLITE_CRASH_TENANT"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper tenant: %v\n", err)
		os.Exit(2)
	}
	session, err := uuid.Parse(os.Getenv("KEEL_SQLITE_CRASH_SESSION"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper session: %v\n", err)
		os.Exit(2)
	}
	if _, err := st.CreateTenantReport(ctx, tenant, "wal-crash"); err != nil {
		fmt.Fprintf(os.Stderr, "helper tenant create: %v\n", err)
		os.Exit(2)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		fmt.Fprintf(os.Stderr, "helper session create: %v\n", err)
		os.Exit(2)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "survives kill"}); err != nil {
		fmt.Fprintf(os.Stderr, "helper append: %v\n", err)
		os.Exit(2)
	}
	// Abrupt exit: no Store.Close, no WAL checkpoint, no test cleanup.
	os.Exit(0)
}

func TestSQLiteWALCrashRecovery(t *testing.T) {
	if os.Getenv("KEEL_SQLITE_CRASH_DIR") != "" {
		t.Skip("helper process")
	}
	ctx := context.Background()
	dir := t.TempDir()
	tenant, session := uuid.New(), uuid.New()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSQLiteWALCrashHelper$")
	cmd.Env = append(os.Environ(),
		"KEEL_SQLITE_CRASH_DIR="+dir,
		"KEEL_SQLITE_CRASH_TENANT="+tenant.String(),
		"KEEL_SQLITE_CRASH_SESSION="+session.String(),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("crash helper: %v\n%s", err, out)
	}
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + filepath.Join(dir, "control.db")})
	if err != nil {
		t.Fatalf("reopen after crash: %v", err)
	}
	defer st.Close()
	if err := st.CheckReady(ctx); err != nil {
		t.Fatalf("ready after crash: %v", err)
	}
	events, err := st.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events after kill = %d err=%v, want 1 (WAL recovery)", len(events), err)
	}
	if string(events[0].Payload) != `{"text":"survives kill"}` {
		t.Fatalf("event payload after crash = %s", events[0].Payload)
	}
}

func TestSQLiteAppendRetriesTransientBusy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "control.db")
	st, err := Open(ctx, Config{
		Backend:           BackendSQLite,
		DSN:               "sqlite:" + controlPath,
		SQLiteBusyTimeout: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := mustCreateSQLiteScope(t, st)

	holder, err := sqliteadapter.Open(ctx, sqliteadapter.Config{
		Path:        tenantFilePath(controlPath, tenant),
		Schema:      sqliteadapter.TenantSchema,
		BusyTimeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("open holder: %v", err)
	}
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatalf("holder begin: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq WHERE tenant_id = $1 AND session_id = $2`,
		tenant.String(), session.String()); err != nil {
		t.Fatalf("holder write: %v", err)
	}
	releaseErr := make(chan error, 1)
	go func() {
		time.Sleep(45 * time.Millisecond)
		releaseErr <- tx.Rollback(ctx)
		holder.Close()
	}()
	seq, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]string{"text": "retry"})
	if rerr := <-releaseErr; rerr != nil {
		t.Fatalf("holder rollback: %v", rerr)
	}
	if err != nil || seq != 1 {
		t.Fatalf("append across a transient busy = seq %d err %v, want retry success", seq, err)
	}
}

func TestSQLiteTenantHandlesBoundDescriptors(t *testing.T) {
	before, ok := openFDCount()
	if !ok {
		t.Skip("file-descriptor counting is unavailable on this platform")
	}
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, Config{
		Backend:                 BackendSQLite,
		DSN:                     "sqlite:" + filepath.Join(dir, "control.db"),
		SQLiteMaxOpenTenants:    1,
		SQLiteTenantConns:       2,
		SQLiteTenantIdleTimeout: time.Hour,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	for i := 0; i < 6; i++ {
		tenant := uuid.New()
		if _, err := st.CreateTenantReport(ctx, tenant, fmt.Sprintf("fd-%d", i)); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, tenant, uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := openFDCount()
	if n := sqliteBackendOf(t, st).openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files = %d, want 1", n)
	}
	if delta := after - before; delta > 40 {
		t.Fatalf("file descriptor delta = %d after 6 tenants with cap 1; want <= 40", delta)
	} else {
		t.Logf("file descriptor delta after 6 tenants (cap 1, 2 conns): %d", delta)
	}
}

func openFDCount() (int, bool) {
	for _, dir := range []string{"/dev/fd", "/proc/self/fd"} {
		entries, err := os.ReadDir(dir)
		if err == nil {
			return len(entries), true
		}
	}
	return 0, false
}
