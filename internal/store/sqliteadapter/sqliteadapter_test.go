package sqliteadapter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store/storage"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(context.Background(), Config{Path: filepath.Join(t.TempDir(), "keel.db")})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// execTenantScoped runs one post-open statement inside a scoped tenant
// transaction. The tenant guard rejects a bare Exec because the scope is set
// per transaction by BeginTenant.
func execTenantScoped(t *testing.T, db *DB, tenantID, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTenant(ctx, tenantID)
	if err != nil {
		t.Fatalf("begin tenant scope: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, statement, args...); err != nil {
		t.Fatalf("scoped exec %q: %v", statement, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit scoped exec %q: %v", statement, err)
	}
}

func TestCapabilitiesAreTruthful(t *testing.T) {
	db := openTestDB(t)
	caps := db.Capabilities()
	if !caps.Durable || !caps.Migrations {
		t.Fatalf("capabilities = %+v, want durable+migrations", caps)
	}
	if caps.RowLevelSecurity || caps.CrossProcessLeases || caps.ListenNotify {
		t.Fatalf("capabilities = %+v, want RLS/leases/notify false", caps)
	}
	if err := caps.Require(storage.Capabilities{Durable: true, Migrations: true}); err != nil {
		t.Fatalf("self requirement failed: %v", err)
	}
	for name, need := range map[string]storage.Capabilities{
		"rls":    {RowLevelSecurity: true},
		"leases": {CrossProcessLeases: true},
		"notify": {ListenNotify: true},
	} {
		if err := caps.Require(need); !errors.Is(err, storage.ErrUnsupported) {
			t.Fatalf("Require(%s) = %v, want ErrUnsupported", name, err)
		}
	}
}

func TestOpenAppliesPragmasAndSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "keel.db")
	db, err := Open(ctx, Config{Path: path, BusyTimeout: 2500 * time.Millisecond})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	checks := map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "1",
		"busy_timeout": "2500",
		"synchronous":  "1",
		"cache_size":   "-2000",
	}
	for pragma, want := range checks {
		var got string
		if err := db.db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", pragma, err)
		}
		if !strings.EqualFold(got, want) {
			t.Fatalf("PRAGMA %s = %q, want %q", pragma, got, want)
		}
	}
	var appID, version int64
	if err := db.db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		t.Fatal(err)
	}
	if appID != tenantSpec.applicationID {
		t.Fatalf("application_id = %#x, want %#x", appID, tenantSpec.applicationID)
	}
	if err := db.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version = %d, want %d", version, tenantSpec.version)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready: %v", err)
	}

	// Restart: opening the same file must be idempotent.
	db.Close()
	db2, err := Open(ctx, Config{Path: path, BusyTimeout: 2500 * time.Millisecond})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()
	if err := db2.CheckReady(ctx); err != nil {
		t.Fatalf("ready after restart: %v", err)
	}
}

func TestControlAndTenantSchemasAreDistinct(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	control, err := Open(ctx, Config{Path: controlPath, Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	if err := control.CheckReady(ctx); err != nil {
		t.Fatalf("control ready: %v", err)
	}
	var name string
	if err := control.QueryRow(ctx,
		`SELECT name FROM sqlite_schema WHERE type='table' AND name='tenant_databases'`).Scan(&name); err != nil {
		t.Fatalf("control catalog table: %v", err)
	}
	control.Close()
	if _, err := Open(ctx, Config{Path: controlPath, Schema: TenantSchema}); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("control file opened as tenant = %v, want ErrIncompatibleSchema", err)
	}

	tenantPath := filepath.Join(t.TempDir(), "tenant.db")
	tenant, err := Open(ctx, Config{Path: tenantPath, Schema: TenantSchema})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CheckReady(ctx); err != nil {
		t.Fatalf("tenant ready: %v", err)
	}
	if err := tenant.QueryRow(ctx,
		`SELECT name FROM sqlite_schema WHERE type='table' AND name='tenant_meta'`).Scan(&name); err != nil {
		t.Fatalf("tenant identity table: %v", err)
	}
	tenant.Close()
	if _, err := Open(ctx, Config{Path: tenantPath, Schema: ControlSchema}); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("tenant file opened as control = %v, want ErrIncompatibleSchema", err)
	}
}

func TestSynchronousPolicyIsHonoured(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{
		Path:        filepath.Join(t.TempDir(), "full.db"),
		Synchronous: "FULL",
	})
	if err != nil {
		t.Fatalf("open FULL: %v", err)
	}
	defer db.Close()
	var got string
	if err := db.db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "2" {
		t.Fatalf("PRAGMA synchronous = %q, want 2 (FULL)", got)
	}
}

func TestOpenRejectsSynchronousOff(t *testing.T) {
	_, err := Open(context.Background(), Config{
		Path:        filepath.Join(t.TempDir(), "off.db"),
		Synchronous: "OFF",
	})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("Open(synchronous=OFF) = %v, want ErrUnsupported (Durable must stay truthful)", err)
	}
}

func TestSubMillisecondBusyTimeoutRoundsUp(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{
		Path:        filepath.Join(t.TempDir(), "busy.db"),
		BusyTimeout: 100 * time.Microsecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1" {
		t.Fatalf("PRAGMA busy_timeout = %q, want 1ms (sub-ms must not round to zero)", got)
	}
}

func TestConnectionAndCacheBounds(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{
		Path:         filepath.Join(t.TempDir(), "bounds.db"),
		MaxOpenConns: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := db.Stats().MaxOpenConnections; got != 2 {
		t.Fatalf("MaxOpenConnections = %d, want 2", got)
	}
	var cache string
	if err := db.db.QueryRowContext(ctx, "PRAGMA cache_size").Scan(&cache); err != nil {
		t.Fatal(err)
	}
	if cache != "-2000" {
		t.Fatalf("cache_size = %q, want -2000 (~2 MiB per connection)", cache)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var one int
			if err := db.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("bounded query: %v", err)
	}
	if got := db.Stats().OpenConnections; got > 2 {
		t.Fatalf("OpenConnections = %d, want <= 2", got)
	}
}

func TestMigrationChecksumMismatchRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "checksum.db")
	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`UPDATE schema_migrations SET checksum = 'deadbeef' WHERE version = ?1`,
		controlSpec.version); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(ctx, Config{Path: path, Schema: ControlSchema}); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("checksum mismatch = %v, want ErrIncompatibleSchema", err)
	}
}

func TestMissingMigrationLedgerRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `DROP TABLE schema_migrations`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(ctx, Config{Path: path, Schema: ControlSchema}); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("missing migration ledger = %v, want ErrIncompatibleSchema", err)
	}
}

func TestCloseWithCheckpointSucceeds(t *testing.T) {
	ctx := context.Background()
	// Naming the tenant pins tenant_meta on the privileged connection; the
	// runtime connection cannot and must not write it.
	db, err := Open(ctx, Config{
		Path:     filepath.Join(t.TempDir(), "close.db"),
		TenantID: "00000000-0000-0000-0000-000000000001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("CloseWithCheckpoint: %v", err)
	}
}

func TestOpenRefusesForeignSQLiteFile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "foreign.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE foreign_data (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	_, err = Open(ctx, Config{Path: path})
	if !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("open foreign file = %v, want ErrIncompatibleSchema", err)
	}
	// The refusal must not have dropped or rewritten the foreign table.
	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := raw.QueryRowContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type='table' AND name='foreign_data'`).Scan(&name); err != nil {
		t.Fatalf("foreign table missing after refusal: %v", err)
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "newer.db")
	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(ctx, Config{Path: path}); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("open newer schema = %v, want ErrIncompatibleSchema", err)
	}
}

func TestOpenRefusesMemory(t *testing.T) {
	if _, err := Open(context.Background(), Config{Path: ":memory:"}); !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("memory open = %v, want ErrUnsupported", err)
	}
}

func TestClassify(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: filepath.Join(t.TempDir(), "control.db"), Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var one int64
	if err := db.QueryRow(ctx, `SELECT 1 WHERE 0`).Scan(&one); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("no rows = %v, want ErrNotFound", err)
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO tenants (tenant_id, name) VALUES ('00000000-0000-0000-0000-000000000001', 'a')`); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx,
		`INSERT INTO tenants (tenant_id, name) VALUES ('00000000-0000-0000-0000-000000000001', 'b')`)
	if !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate primary key = %v, want ErrConflict", err)
	}

	if _, err := db.Exec(ctx, `CREATE TABLE parent (id INTEGER PRIMARY KEY, tenant_id TEXT UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx,
		`CREATE TABLE child (id INTEGER PRIMARY KEY, tenant_id TEXT,
		                     FOREIGN KEY (tenant_id) REFERENCES parent (tenant_id))`); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO child (id, tenant_id) VALUES (1, 'missing')`)
	if !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("foreign key violation = %v, want ErrConflict", err)
	}
}

func TestNestedSavepoint(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: filepath.Join(t.TempDir(), "control.db"), Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('outer', 'outer')`); err != nil {
		t.Fatal(err)
	}
	nested, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nested.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('inner', 'inner')`); err != nil {
		t.Fatal(err)
	}
	if err := nested.Rollback(ctx); err != nil {
		t.Fatalf("nested rollback: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM tenants`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("tenant count = %d, want only the outer row", count)
	}
}

func TestConcurrentMigrationsAgree(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "concurrent.db")
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			db, err := Open(ctx, Config{Path: path, BusyTimeout: 10 * time.Second})
			if err != nil {
				errs[i] = err
				return
			}
			errs[i] = db.CheckReady(ctx)
			db.Close()
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent open %d: %v", i, err)
		}
	}
}

func TestTenantSchemaUpgradesFromV1(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range tenantSchemaV1 {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("apply v1 statement: %v", err)
		}
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '00000000-0000-0000-0000-000000000001')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES ('00000000-0000-0000-0000-000000000001', 'session')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v1 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version after upgrade = %d, want %d", version, tenantSpec.version)
	}
	var runs int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM runs`).Scan(&runs); err != nil {
		t.Fatalf("runs table after upgrade: %v", err)
	}
	var stateOwner string
	if err := db.QueryRow(ctx,
		`SELECT state_owner FROM sessions
		  WHERE tenant_id = '00000000-0000-0000-0000-000000000001' AND session_id = 'session'`).
		Scan(&stateOwner); err != nil {
		t.Fatalf("state_owner after upgrade: %v", err)
	}
	if stateOwner != "keel" {
		t.Fatalf("pre-existing session state_owner = %q, want keel", stateOwner)
	}
}

func TestTenantSchemaUpgradesFromV2(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:2] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const tenant = "00000000-0000-0000-0000-000000000002"
	const session = "00000000-0000-0000-0000-0000000000a2"
	for _, statement := range []string{
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '` + tenant + `')`,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('` + tenant + `', '` + session + `', 2)`,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload)
		 VALUES ('` + tenant + `', '` + session + `', 1, 'user.message', '{"text":"before-v3"}')`,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin, created_seq, updated_seq)
		 VALUES ('` + tenant + `', '` + session + `', '00000000-0000-0000-0000-0000000000c2', 'old card', 'open', 'session', 1, 1)`,
		`INSERT INTO submissions (tenant_id, request_id, session_id, submission_id)
		 VALUES ('` + tenant + `', 'old-req', '` + session + `', '00000000-0000-0000-0000-0000000000d2')`,
		`INSERT INTO runs (tenant_id, session_id, status, attempts)
		 VALUES ('` + tenant + `', '` + session + `', 'pending', 2)`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("insert v2 data: %v", err)
		}
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v2 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after tenant schema upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version after upgrade = %d, want %d", version, tenantSpec.version)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 3`).Scan(&stored); err != nil {
		t.Fatalf("v3 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[2]); stored != want {
		t.Fatalf("v3 checksum = %s, want %s", stored, want)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if want := int64(len(tenantSpec.migrations)); ledger != want {
		t.Fatalf("schema_migrations rows = %d, want %d", ledger, want)
	}

	// Old rows survive the append-only migration untouched.
	var (
		nextSeq  int64
		payload  string
		card     string
		request  string
		attempts int64
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&nextSeq); err != nil {
		t.Fatalf("session after upgrade: %v", err)
	}
	if nextSeq != 3 {
		t.Fatalf("session next_seq = %d, want 3 (migrated run.canceled allocated one seq)", nextSeq)
	}
	if err := db.QueryRow(ctx,
		`SELECT payload FROM events WHERE tenant_id = ?1 AND session_id = ?2 AND seq = 1`,
		tenant, session).Scan(&payload); err != nil {
		t.Fatalf("event after upgrade: %v", err)
	}
	if payload != `{"text":"before-v3"}` {
		t.Fatalf("event payload = %q", payload)
	}
	if err := db.QueryRow(ctx,
		`SELECT title FROM task_cards WHERE tenant_id = ?1`, tenant).Scan(&card); err != nil {
		t.Fatalf("task card after upgrade: %v", err)
	}
	if card != "old card" {
		t.Fatalf("task card title = %q", card)
	}
	if err := db.QueryRow(ctx,
		`SELECT request_id FROM submissions WHERE tenant_id = ?1`, tenant).Scan(&request); err != nil {
		t.Fatalf("submission after upgrade: %v", err)
	}
	if request != "old-req" {
		t.Fatalf("submission request = %q", request)
	}
	if err := db.QueryRow(ctx,
		`SELECT attempt_count FROM runs WHERE tenant_id = ?1`, tenant).Scan(&attempts); err != nil {
		t.Fatalf("run after upgrade: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("run attempts = %d, want 2", attempts)
	}

	// Every table added after v2 exists and starts empty for a v2 file.
	for _, table := range []string{
		"blobs", "blob_chunks", "blob_refs", "tenant_usage", "tasks", "task_events",
		"plugin_state", "plugin_config", "plugin_dependency",
		"file_manifest", "session_snapshot",
	} {
		var rows int64
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&rows); err != nil {
			t.Fatalf("%s after upgrade: %v", table, err)
		}
		if rows != 0 {
			t.Fatalf("%s rows after upgrade = %d, want 0", table, rows)
		}
	}
}

// TestControlSchemaUpgradesFromV1 pins the append-only control upgrade that
// adds the handoff audit. A version-1 control file keeps its tenant registry
// and catalog rows; version 2 adds runtime_instances and handoffs and records
// its checksum in the ledger.
func TestControlSchemaUpgradesFromV1(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control-v1.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", controlSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range controlSchemaV1 {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("apply v1 statement: %v", err)
		}
	}
	const tenant = "00000000-0000-0000-0000-0000000000c1"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, checksum) VALUES (1, ?1)`,
		migrationChecksum(controlSpec.migrations[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenants (tenant_id, name) VALUES (?1, 'before-v2')`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_databases (tenant_id, database_file, initialized)
		 VALUES (?1, 'tenant.db', 1)`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open v1 control file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("control ready after upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != controlSpec.version {
		t.Fatalf("control user_version after upgrade = %d, want %d", version, controlSpec.version)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 2`).Scan(&stored); err != nil {
		t.Fatalf("v2 ledger row: %v", err)
	}
	if want := migrationChecksum(controlSpec.migrations[1]); stored != want {
		t.Fatalf("v2 checksum = %s, want %s", stored, want)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if want := int64(len(controlSpec.migrations)); ledger != want {
		t.Fatalf("schema_migrations rows = %d, want %d", ledger, want)
	}
	var name string
	if err := db.QueryRow(ctx, `SELECT name FROM tenants WHERE tenant_id = ?1`, tenant).Scan(&name); err != nil {
		t.Fatalf("tenant row after upgrade: %v", err)
	}
	if name != "before-v2" {
		t.Fatalf("tenant name = %q, want before-v2", name)
	}
	var initialized int64
	if err := db.QueryRow(ctx,
		`SELECT initialized FROM tenant_databases WHERE tenant_id = ?1`, tenant).Scan(&initialized); err != nil {
		t.Fatalf("catalog row after upgrade: %v", err)
	}
	if initialized != 1 {
		t.Fatalf("catalog initialized = %d, want 1", initialized)
	}
	for _, table := range []string{"runtime_instances", "handoffs"} {
		var rows int64
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&rows); err != nil {
			t.Fatalf("%s after upgrade: %v", table, err)
		}
		if rows != 0 {
			t.Fatalf("%s rows after upgrade = %d, want 0", table, rows)
		}
	}
}

// TestControlSchemaRefusesAdHocV2Table pins the migration's refusal to adopt a
// hand-made table carrying a v2 name. Both tables are plain CREATE TABLE, so an
// unknown layout fails instead of being silently kept.
func TestControlSchemaRefusesAdHocV2Table(t *testing.T) {
	for _, table := range []string{"runtime_instances", "handoffs"} {
		t.Run(table, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "control-adhoc.db")
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", controlSpec.applicationID)); err != nil {
				t.Fatal(err)
			}
			for _, statement := range controlSchemaV1 {
				if _, err := raw.ExecContext(ctx, statement); err != nil {
					t.Fatalf("apply v1 statement: %v", err)
				}
			}
			if _, err := raw.ExecContext(ctx, `CREATE TABLE `+table+` (payload TEXT)`); err != nil {
				t.Fatal(err)
			}
			if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 1"); err != nil {
				t.Fatal(err)
			}
			raw.Close()

			_, err = Open(ctx, Config{Path: path, Schema: ControlSchema})
			if err == nil {
				t.Fatalf("opening a v1 control file with an ad-hoc %s table succeeded; want a refused migration", table)
			}
			if !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("migration error = %v, want an already-exists refusal", err)
			}
		})
	}
}

// TestTenantSchemaRefusesAdHocV3Table pins the migration's refusal to adopt an
// ad-hoc table that happens to carry a v3 name: the v3 statements are plain
// CREATE TABLE, so an unknown layout fails instead of being silently kept.
func TestTenantSchemaRefusesAdHocV3Table(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "adhoc-v2.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:2] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE blobs (payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	_, err = Open(ctx, Config{Path: path})
	if err == nil {
		t.Fatal("opening a v2 file with an ad-hoc blobs table succeeded; want a refused migration")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("migration error = %v, want an already-exists refusal", err)
	}
}

// TestTenantSchemaRefusesAdHocV4Table is the same refusal for the v4 names:
// a v3 file that already has a hand-made plugin_state table is not adopted.
func TestTenantSchemaRefusesAdHocV4Table(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "adhoc-v3.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:3] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE plugin_state (payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	_, err = Open(ctx, Config{Path: path})
	if err == nil {
		t.Fatal("opening a v3 file with an ad-hoc plugin_state table succeeded; want a refused migration")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("migration error = %v, want an already-exists refusal", err)
	}
}

// TestTenantSchemaUpgradesFromV4 pins the append-only v5 migration: an
// official v4 tenant file (plugin-platform schema) keeps every row and gains
// the file manifest and snapshot tables.
func TestTenantSchemaUpgradesFromV4(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v4.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:4] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const tenant = "00000000-0000-0000-0000-000000000003"
	for _, statement := range []string{
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '` + tenant + `')`,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value) VALUES ('` + tenant + `', 'keel.board', 'cursor', '7')`,
		`INSERT INTO plugin_config (tenant_id, plugin_id, document) VALUES ('` + tenant + `', 'keel.board', '{"channel":"ops"}')`,
		`INSERT INTO plugin_dependency (tenant_id, plugin_id, requires, state) VALUES ('` + tenant + `', 'keel.board', '[]', 'ready')`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("insert v4 data: %v", err)
		}
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 4"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v4 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v5 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version after upgrade = %d, want %d", version, tenantSpec.version)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if want := int64(len(tenantSpec.migrations)); ledger != want {
		t.Fatalf("schema_migrations rows = %d, want %d", ledger, want)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 5`).Scan(&stored); err != nil {
		t.Fatalf("v5 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[4]); stored != want {
		t.Fatalf("v5 checksum = %s, want %s", stored, want)
	}
	// The v4 plugin-platform rows survive untouched.
	var value, document, state string
	if err := db.QueryRow(ctx,
		`SELECT value FROM plugin_state WHERE tenant_id = ?1`, tenant).Scan(&value); err != nil {
		t.Fatalf("plugin state after upgrade: %v", err)
	}
	if value != "7" {
		t.Fatalf("plugin state value = %q, want 7", value)
	}
	if err := db.QueryRow(ctx,
		`SELECT document FROM plugin_config WHERE tenant_id = ?1`, tenant).Scan(&document); err != nil {
		t.Fatalf("plugin config after upgrade: %v", err)
	}
	if document != `{"channel":"ops"}` {
		t.Fatalf("plugin config document = %q", document)
	}
	if err := db.QueryRow(ctx,
		`SELECT state FROM plugin_dependency WHERE tenant_id = ?1`, tenant).Scan(&state); err != nil {
		t.Fatalf("plugin dependency after upgrade: %v", err)
	}
	if state != "ready" {
		t.Fatalf("plugin dependency state = %q", state)
	}
	// The new tables exist and are writable with the PostgreSQL column shapes.
	execTenantScoped(t, db, tenant, `
		INSERT INTO file_manifest (tenant_id, session_id, path, hash, mode, size, updated_seq, last_task_id)
		VALUES (?1, ?2, 'a.txt', ?3, 420, 3, 9, NULL)`,
		tenant, "00000000-0000-0000-0000-0000000000a3", strings.Repeat("a", 64))
	execTenantScoped(t, db, tenant, `
		INSERT INTO session_snapshot (tenant_id, session_id, seq, tree_hash)
		VALUES (?1, ?2, 9, ?3)`,
		tenant, "00000000-0000-0000-0000-0000000000a3", strings.Repeat("b", 64))
}

// TestTenantSchemaRefusesAdHocV5Table is the same refusal for the v5 names: a
// v4 file that already has a hand-made file_manifest table is not adopted.
func TestTenantSchemaRefusesAdHocV5Table(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "adhoc-v4.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:4] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE file_manifest (payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 4"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	_, err = Open(ctx, Config{Path: path})
	if err == nil {
		t.Fatal("opening a v4 file with an ad-hoc file_manifest table succeeded; want a refused migration")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("migration error = %v, want an already-exists refusal", err)
	}
}

// TestTenantSchemaUpgradesFromV5 pins the append-only v6 migration: an official
// v5 tenant file (file-manifest schema) keeps every row and gains the approval
// provenance and notification tables.
func TestTenantSchemaUpgradesFromV5ToV6(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v5.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:5] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const tenant = "00000000-0000-0000-0000-000000000004"
	session := "00000000-0000-0000-0000-0000000000b4"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO file_manifest (tenant_id, session_id, path, hash, mode, size, updated_seq)
		 VALUES ('`+tenant+`', '`+session+`', 'kept.txt', 'abc', 420, 3, 7)`); err != nil {
		t.Fatalf("insert v5 manifest: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO session_snapshot (tenant_id, session_id, seq, tree_hash)
		 VALUES ('`+tenant+`', '`+session+`', 7, 'tree')`); err != nil {
		t.Fatalf("insert v5 snapshot: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 5"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v5 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v6 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version after upgrade = %d, want %d", version, tenantSpec.version)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if want := int64(len(tenantSpec.migrations)); ledger != want {
		t.Fatalf("schema_migrations rows = %d, want %d", ledger, want)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 6`).Scan(&stored); err != nil {
		t.Fatalf("v6 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[5]); stored != want {
		t.Fatalf("v6 checksum = %s, want %s", stored, want)
	}
	// The v5 rows survive untouched.
	var hash, tree string
	if err := db.QueryRow(ctx,
		`SELECT hash FROM file_manifest WHERE tenant_id = ?1 AND path = 'kept.txt'`, tenant).Scan(&hash); err != nil {
		t.Fatalf("manifest after upgrade: %v", err)
	}
	if hash != "abc" {
		t.Fatalf("manifest hash = %q, want abc", hash)
	}
	if err := db.QueryRow(ctx,
		`SELECT tree_hash FROM session_snapshot WHERE tenant_id = ?1 AND seq = 7`, tenant).Scan(&tree); err != nil {
		t.Fatalf("snapshot after upgrade: %v", err)
	}
	if tree != "tree" {
		t.Fatalf("snapshot tree = %q", tree)
	}
	// The new tables exist and are writable with the PostgreSQL column shapes.
	execTenantScoped(t, db, tenant, `
		INSERT INTO approval_provenance
		  (tenant_id, session_id, decision_id, kind, mode, status, validated, "escape", context)
		VALUES (?1, ?2, ?3, 'approval.confirm', 'confirm', 'open', 0, 0, '{}')`,
		tenant, session, "00000000-0000-0000-0000-0000000000c4")
	execTenantScoped(t, db, tenant, `
		INSERT INTO notifications
		  (tenant_id, notification_id, session_id, body, status, created_at, deadline, consumers)
		VALUES (?1, ?2, ?3, 'hello', 'created', 1, 2, '[]')`,
		tenant, "00000000-0000-0000-0000-0000000000d4", session)
}

// TestTenantSchemaRefusesAdHocV6Table is the same refusal for the v6 names: a
// v5 file that already has a hand-made notifications table is not adopted.
func TestTenantSchemaRefusesAdHocV6Table(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "adhoc-v5.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:5] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE notifications (payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 5"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	_, err = Open(ctx, Config{Path: path})
	if err == nil {
		t.Fatal("opening a v5 file with an ad-hoc notifications table succeeded; want a refused migration")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("migration error = %v, want an already-exists refusal", err)
	}
}

func TestSchemaContainsNoPostgresOnlyConstructs(t *testing.T) {
	forbidden := []string{
		"jsonb", "timestamptz", "bigserial", "::", "DO $$", "make_interval",
		"GREATEST(", "FOR UPDATE", "SKIP LOCKED", "= ANY(", "@>", "pg_",
		"CREATE TRIGGER", "CREATE POLICY", "ROW LEVEL SECURITY",
	}
	for _, spec := range []schemaSpec{controlSpec, tenantSpec} {
		for _, m := range spec.migrations {
			for _, statement := range m.statements {
				lower := strings.ToLower(statement)
				for _, token := range forbidden {
					if strings.Contains(lower, strings.ToLower(token)) {
						t.Fatalf("%s schema statement contains PostgreSQL-only %q:\n%s", spec.name, token, statement)
					}
				}
			}
		}
	}
}

func TestSchemaCreatesNoDuplicateObjectsOnRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "idempotent.db")
	var baseline map[string]bool
	for i := 0; i < 3; i++ {
		db, err := Open(ctx, Config{Path: path})
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		objects := schemaObjects(t, db)
		if len(objects) == 0 {
			t.Fatal("schema was not created")
		}
		if !objects["table:schema_migrations"] {
			t.Fatalf("migration ledger missing from %v", objects)
		}
		if baseline == nil {
			baseline = objects
		} else if !maps.Equal(baseline, objects) {
			t.Fatalf("schema object set changed on restart:\nfirst: %v\nnext:  %v", baseline, objects)
		}
		db.Close()
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file: %v", err)
	}
}

func schemaObjects(t *testing.T, db *DB) map[string]bool {
	t.Helper()
	rows, err := db.Query(context.Background(),
		`SELECT type || ':' || name FROM sqlite_schema
		 WHERE type IN ('table','index') AND name NOT LIKE 'sqlite_%'`)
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

func TestBusyTimeoutIsTransient(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "busy.db")
	db1, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	db2, err := Open(ctx, Config{Path: path, Schema: ControlSchema, BusyTimeout: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	tx, err := db1.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('holder', 'holder')`); err != nil {
		t.Fatal(err)
	}
	_, err = db2.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('blocked', 'blocked')`)
	if !errors.Is(err, storage.ErrTransient) {
		t.Fatalf("write under a held writer lock = %v, want ErrTransient", err)
	}
}

func TestBeginUsesImmediateLock(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "immediate.db")
	db1, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	db2, err := Open(ctx, Config{Path: path, Schema: ControlSchema, BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	tx, err := db1.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('a', 'a')`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		tx2, err := db2.Begin(ctx)
		if err != nil {
			done <- err
			return
		}
		if _, err := tx2.Exec(ctx, `INSERT INTO tenants (tenant_id, name) VALUES ('b', 'b')`); err != nil {
			done <- errors.Join(err, tx2.Rollback(ctx))
			return
		}
		done <- tx2.Commit(ctx)
	}()
	select {
	case err := <-done:
		t.Fatalf("second writer completed while the first transaction held the writer lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("second writer: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("second writer did not proceed after the first commit")
	}
	var count int64
	if err := db1.QueryRow(ctx, `SELECT count(*) FROM tenants`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("tenant count = %d, want 2", count)
	}
}

func TestClassifyPreservesCause(t *testing.T) {
	err := Classify(fmt.Errorf("wrap: %w", sql.ErrNoRows))
	var cause error = sql.ErrNoRows
	if !errors.Is(err, cause) {
		t.Fatalf("cause lost: %v", err)
	}
}
