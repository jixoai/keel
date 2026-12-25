package sqliteadapter

// Tenant schema v7 is the kernel core-log append: external_status, the
// read-only fencing authority (owner/owner_epoch/lease_until) and the partial
// events_assistant_scan index. This test pins the v6 -> v7 step: an official
// v6 file keeps its session rows and next_seq, gains the columns with
// defaults, and the new index exists. (Open also applies v8; the dedicated
// v7 -> v8 test covers runs.read_watermark.)

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV6ToV7(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v6.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:6] {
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
	const tenant = "00000000-0000-0000-0000-000000000005"
	const session = "00000000-0000-0000-0000-0000000000b5"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenant+`', '`+session+`', 7)`); err != nil {
		t.Fatalf("insert v6 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 6"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v6 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v7 upgrade: %v", err)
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
		`SELECT checksum FROM schema_migrations WHERE version = 7`).Scan(&stored); err != nil {
		t.Fatalf("v7 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[6]); stored != want {
		t.Fatalf("v7 checksum = %s, want %s", stored, want)
	}

	// The v6 session survives; the new columns read as the native/no-lease
	// defaults.
	var (
		next           int64
		externalStatus string
		owner          string
		ownerEpoch     int64
		leaseIsNull    bool
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq, external_status, COALESCE(owner, ''), owner_epoch,
		        lease_until IS NULL
		 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&next, &externalStatus, &owner, &ownerEpoch, &leaseIsNull); err != nil {
		t.Fatalf("upgraded session: %v", err)
	}
	if next != 7 {
		t.Fatalf("next_seq after upgrade = %d, want 7", next)
	}
	if externalStatus != "" || owner != "" || ownerEpoch != 0 || !leaseIsNull {
		t.Fatalf("kernel defaults = status %q owner %q epoch %d null=%v", externalStatus, owner, ownerEpoch, leaseIsNull)
	}

	var index int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name = 'events_assistant_scan'`).Scan(&index); err != nil {
		t.Fatal(err)
	}
	if index != 1 {
		t.Fatalf("events_assistant_scan count = %d, want 1", index)
	}
}
