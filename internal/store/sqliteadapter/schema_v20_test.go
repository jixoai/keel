package sqliteadapter

// Tenant schema v20 adds the Bot identity facts of issue #66: the default
// thinking level and the avatar document. This test pins the v19 -> v20
// upgrade: an official v19 file keeps its Bot row, both columns are added with
// the documented defaults ('' and NULL), the upgraded row is writable, and the
// migration ledger records v20.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV19ToV20(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v19.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:19] {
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
		tenantID  = "00000000-0000-0000-0000-000000000019"
		accountID = "00000000-0000-0000-0000-0000000000a9"
		roleID    = "00000000-0000-0000-0000-0000000000b9"
		profileID = "00000000-0000-0000-0000-0000000000c9"
		botID     = "v19-bot"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO accounts (tenant_id, account_id, username, display_name, kind)
		 VALUES (?1, ?2, 'v19-owner', 'V19 Owner', 'bot')`, tenantID, accountID); err != nil {
		t.Fatalf("insert v19 account: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO roles (tenant_id, role_id, name) VALUES (?1, ?2, 'V19 Role')`,
		tenantID, roleID); err != nil {
		t.Fatalf("insert v19 role: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id)
		 VALUES (?1, ?2, ?3, ?4)`, tenantID, profileID, accountID, roleID); err != nil {
		t.Fatalf("insert v19 profile: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO bots (tenant_id, bot_id, name, profile_id, model_kind, default_model, harness)
		 VALUES (?1, ?2, 'V19 Bot', ?3, 'text', '{"providerId":"p","modelId":"m"}', '{}')`,
		tenantID, botID, profileID); err != nil {
		t.Fatalf("insert v19 bot: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 19"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v19 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v20 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 20 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v20)", version, tenantSpec.version)
	}

	// The v19 Bot row survived and the new columns carry the documented
	// defaults.
	var (
		reasoning string
		avatar    sql.NullString
		name      string
	)
	if err := db.QueryRow(ctx,
		`SELECT name, default_reasoning, avatar FROM bots
		  WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID).
		Scan(&name, &reasoning, &avatar); err != nil {
		t.Fatalf("read upgraded bot: %v", err)
	}
	if name != "V19 Bot" || reasoning != "" || avatar.Valid {
		t.Fatalf("upgraded bot = (%q, %q, %v), want (V19 Bot, '', NULL)", name, reasoning, avatar)
	}

	// Both columns are writable on the upgraded row, including the NULL clear.
	if _, err := db.Exec(ctx,
		`UPDATE bots SET default_reasoning = 'high',
		        avatar = '{"kind":"text","text":"K","preset":0}'
		  WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID); err != nil {
		t.Fatalf("write new bot columns: %v", err)
	}
	var rawAvatar string
	if err := db.QueryRow(ctx,
		`SELECT default_reasoning, avatar FROM bots
		  WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID).
		Scan(&reasoning, &rawAvatar); err != nil {
		t.Fatalf("read written bot columns: %v", err)
	}
	if reasoning != "high" || rawAvatar != `{"kind":"text","text":"K","preset":0}` {
		t.Fatalf("written bot columns = (%q, %q)", reasoning, rawAvatar)
	}
	if _, err := db.Exec(ctx,
		`UPDATE bots SET avatar = NULL WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID); err != nil {
		t.Fatalf("clear avatar: %v", err)
	}

	// The ledger records v20 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
}
