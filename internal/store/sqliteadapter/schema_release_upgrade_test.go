package sqliteadapter

// The upgrade path a shipped version actually takes.
//
// v0.17.0 databases are at tenant schema v22. v0.18.0 is v26, so a real
// upgrade crosses four migrations (v23 projects, v24 pin_sort_state, v25
// devices, v26 frozen columns) in one open. The v27 sandbox layer and the v28
// notification devices extend the same path: a v22 file must still open on the
// current binary. The per-step tests each start from a synthetic file at
// version N-1; none of them proves that the file a user actually has still
// opens and keeps its rows after every step. This test does.
//
// If a future release adds another migration, update the starting version here
// to the schema the previous shipped version carried — that is the whole point
// of the test.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromTheLastReleasedVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v22.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:22] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const tenantID = "00000000-0000-0000-0000-000000000022"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, ?1)`, tenantID); err != nil {
		t.Fatal(err)
	}
	// A v22-era session row must survive all four migrations.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?1, 's-v22')`,
		tenantID); err != nil {
		t.Fatalf("insert v22 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 22"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v22 db with v26 binary: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var ver int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver != tenantSpec.version {
		t.Fatalf("user_version = %d, want %d", ver, tenantSpec.version)
	}
	// The new tables from v23-v25 and v28 must exist; the v26 columns must exist.
	for _, table := range []string{"projects", "project_members", "project_sessions", "session_pins", "pin_sort_state", "devices", "notification_devices"} {
		var n int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?1`, table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("table %s missing after v22->v26", table)
		}
	}
	var frozenCols int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM pragma_table_info('sessions') WHERE name LIKE 'frozen_%' OR name='freeze_reason'`).Scan(&frozenCols); err != nil {
		t.Fatal(err)
	}
	if frozenCols != 4 {
		t.Fatalf("freeze columns = %d, want 4", frozenCols)
	}
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id=?1 AND session_id='s-v22'`, tenantID).Scan(&state); err != nil {
		t.Fatalf("v22 session lost: %v", err)
	}
	if state != "active" {
		t.Fatalf("session state = %q", state)
	}
	t.Logf("v0.17.0 (v22) -> v%d upgrade OK: 7 new tables, 4 freeze columns, session preserved", ver)
}
