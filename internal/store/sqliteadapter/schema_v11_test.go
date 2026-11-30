package sqliteadapter

// Tenant schema v11 adds the identity/auth tables (accounts, roles, profiles,
// bots, team bots, permission groups/grants, resource relations, auth sessions
// and events, bot API keys). This test pins the v10 -> v11 upgrade: an official
// v10 file keeps its session row, the new tables are created, and the migration
// ledger records v11.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV10ToV11(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v10.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:10] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const tenant = "00000000-0000-0000-0000-000000000010"
	const session = "00000000-0000-0000-0000-0000000000c0"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq, bot_id, account_id, created_by_account_id)
		 VALUES ('`+tenant+`', '`+session+`', 4,
		         '00000000-0000-0000-0000-0000000000b0', '00000000-0000-0000-0000-0000000000a0', '00000000-0000-0000-0000-0000000000a0')`); err != nil {
		t.Fatalf("insert v9 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 10"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v9 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v11 upgrade: %v", err)
	}
	for _, table := range []string{
		"accounts", "roles", "profiles", "bots", "team_bots",
		"permission_groups", "permission_group_members", "permission_group_grants",
		"permission_grants", "resource_relations", "auth_sessions", "auth_events",
		"bot_api_keys",
	} {
		var count int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = $1`,
			table).Scan(&count); err != nil {
			t.Fatalf("inspect %s: %v", table, err)
		}
		if count != 1 {
			t.Fatalf("table %s is missing after v11 upgrade", table)
		}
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
		`SELECT checksum FROM schema_migrations WHERE version = 11`).Scan(&stored); err != nil {
		t.Fatalf("v11 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[10]); stored != want {
		t.Fatalf("v11 checksum = %s, want %s", stored, want)
	}

	// The v9 session survives with its ownership projection intact.
	var (
		next      int64
		botID     sql.NullString
		account   sql.NullString
		createdBy sql.NullString
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq, bot_id, account_id, created_by_account_id
		 FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenant, session).Scan(&next, &botID, &account, &createdBy); err != nil {
		t.Fatalf("upgraded session: %v", err)
	}
	if next != 4 || !botID.Valid || !account.Valid || createdBy.String != account.String {
		t.Fatalf("session after upgrade = next %d bot %v account %v created_by %v",
			next, botID, account, createdBy)
	}
}
