//go:build sqlite

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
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
			if st.Pool() != nil {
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

func TestSQLiteFileLifecycleAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "keel.db")
	st := openSQLiteTestStore(t, path)

	tenant, session := uuid.New(), uuid.New()
	tenantPath := filepath.Join(filepath.Dir(path), "tenants", tenant.String()+".db")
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
	for _, want := range []string{"tenant_meta", "sessions", "events", "checkpoints", "checkpoint_requests", "submissions", "task_cards"} {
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
	_ = st.CreateSession(ctx, tenantA, uuid.New())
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

	assertUnsupported("EnqueueRun", st.EnqueueRun(ctx, tenant, session))
	if _, err := st.ArchiveSession(ctx, tenant, session); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ArchiveSession = %v, want ErrUnsupported", err)
	}
	if _, err := st.CountPendingRuns(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("CountPendingRuns = %v, want ErrUnsupported", err)
	}
	if _, err := st.ListTenants(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ListTenants = %v, want ErrUnsupported", err)
	}
	if _, err := st.PruneCheckpoints(ctx, tenant, session, 1, time.Hour); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("PruneCheckpoints = %v, want ErrUnsupported", err)
	}
	assertUnsupported("ReplaceTaskSessionProjection", st.ReplaceTaskSessionProjection(ctx, tenant, session, nil, nil))
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: uuid.New(), BotID: "bot",
		AccountID: uuid.New(), CreatedByAccountID: uuid.New(),
	}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("CreateOwnedSession = %v, want ErrUnsupported", err)
	}
	if _, err := st.GetTenantConfig(ctx, tenant); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("GetTenantConfig = %v, want ErrUnsupported", err)
	}
	if _, err := st.GetSessionInfo(ctx, tenant, session); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("GetSessionInfo = %v, want ErrUnsupported", err)
	}
	if _, _, err := st.Submit(ctx, tenant, "request", session, uuid.New()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Submit = %v, want ErrUnsupported", err)
	}
	if _, err := st.ListTaskEventRows(ctx, tenant, session, uuid.New()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ListTaskEventRows = %v, want ErrUnsupported", err)
	}
	assertUnsupported("ApplyRLS", st.ApplyRLS(ctx))
	if err := st.TenantScoped(ctx, tenant, func(TenantTx) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("TenantScoped = %v, want ErrUnsupported", err)
	}
	if err := st.OperatorScoped(ctx, func(TenantTx) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("OperatorScoped = %v, want ErrUnsupported", err)
	}
	if _, err := st.Acquire(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Acquire = %v, want ErrUnsupported", err)
	}
	if err := st.WithMCPOAuthRefreshLock(ctx, tenant, "server", time.Second, func(context.Context) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("WithMCPOAuthRefreshLock = %v, want ErrUnsupported", err)
	}
	if st.Pool() != nil {
		t.Fatal("Pool() must be nil for SQLite")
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
