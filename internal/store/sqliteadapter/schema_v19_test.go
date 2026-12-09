package sqliteadapter

// Tenant schema v19 adds the session fork origin columns and the per-session
// checkpoint policy override table. This test pins the v18 -> v19 upgrade: an
// official v18 file keeps its session row, the new columns are added with
// NULL/0 defaults, the new table is guarded, a foreign tenant is refused, and
// the migration ledger records v19.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV18ToV19(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v18.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:18] {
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
	const (
		tenantID  = "00000000-0000-0000-0000-000000000018"
		sessionID = "00000000-0000-0000-0000-0000000000e8"
		foreignID = "00000000-0000-0000-0000-0000000000a8"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 7)`); err != nil {
		t.Fatalf("insert v18 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 18"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v18 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v19 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 19 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v19)", version, tenantSpec.version)
	}

	// The v18 session row survived and the new columns default to NULL/0.
	var (
		parent  sql.NullString
		origin  int64
		tree    sql.NullString
		anchor  int64
		nextSeq int64
	)
	if err := db.QueryRow(ctx,
		`SELECT fork_parent_session_id, fork_origin_seq, fork_tree_hash,
		        fork_anchor_seq, next_seq
		   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).
		Scan(&parent, &origin, &tree, &anchor, &nextSeq); err != nil {
		t.Fatalf("read upgraded session: %v", err)
	}
	if parent.Valid || tree.Valid || origin != 0 || anchor != 0 {
		t.Fatalf("new fork columns = (%v, %d, %v, %d), want (NULL, 0, NULL, 0)",
			parent, origin, tree, anchor)
	}
	if nextSeq != 7 {
		t.Fatalf("v18 next_seq = %d, want 7", nextSeq)
	}

	// The fork columns are writable on the upgraded row.
	if _, err := db.Exec(ctx,
		`UPDATE sessions
		    SET fork_parent_session_id = ?3, fork_origin_seq = 4,
		        fork_tree_hash = 'sha256:tree', fork_config_hash = 'sha256:config',
		        fork_tool_manifest_hash = 'sha256:manifest', fork_anchor_seq = 3
		  WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID, "00000000-0000-0000-0000-000000000099"); err != nil {
		t.Fatalf("write fork columns: %v", err)
	}

	// The override table exists and a row can be written; the tenant guard
	// rejects a foreign-tenant row.
	if _, err := db.Exec(ctx,
		`INSERT INTO session_checkpoint_policies (tenant_id, session_id, policy, revision)
		 VALUES (?1, ?2, '{"ttlHours":6}', 1)`, tenantID, sessionID); err != nil {
		t.Fatalf("insert checkpoint policy: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO session_checkpoint_policies (tenant_id, session_id, policy, revision)
		 VALUES (?1, ?2, '{}', 1)`, foreignID, sessionID); err == nil {
		t.Fatal("guard admitted a foreign tenant checkpoint policy")
	}

	// The fork index exists.
	var indexes int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema
		  WHERE type = 'index' AND name = 'sessions_fork_parent'`).Scan(&indexes); err != nil {
		t.Fatalf("inspect fork index: %v", err)
	}
	if indexes != 1 {
		t.Fatal("sessions_fork_parent is missing after v19 upgrade")
	}

	// The ledger records v19 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
}
