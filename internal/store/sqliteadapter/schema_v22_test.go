package sqliteadapter

// Tenant schema v22 adds board_channel_meta (issue #187). This test pins the
// v21 -> v22 upgrade: an official v21 file keeps its account/bot/session/event
// rows, the new table arrives with the same "no row means defaults" contract
// on PostgreSQL and SQLite, an insert may omit updated_at (the SQLite default
// matches PostgreSQL's now()), and the migration ledger records v22.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV21ToV22(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v21.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:21] {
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
		tenantID  = "00000000-0000-0000-0000-000000000022"
		accountID = "00000000-0000-0000-0000-0000000000a2"
		roleID    = "00000000-0000-0000-0000-0000000000b2"
		profileID = "00000000-0000-0000-0000-0000000000c2"
		botID     = "v21-bot"
		sessionID = "00000000-0000-0000-0000-0000000000d2"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO accounts (tenant_id, account_id, username, display_name, kind)
		 VALUES (?1, ?2, 'v21-owner', 'V21 Owner', 'bot')`, tenantID, accountID); err != nil {
		t.Fatalf("insert v21 account: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO roles (tenant_id, role_id, name) VALUES (?1, ?2, 'V21 Role')`,
		tenantID, roleID); err != nil {
		t.Fatalf("insert v21 role: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id)
		 VALUES (?1, ?2, ?3, ?4)`, tenantID, profileID, accountID, roleID); err != nil {
		t.Fatalf("insert v21 profile: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO bots (tenant_id, bot_id, name, profile_id, model_kind, default_model,
		                   harness, media_models)
		 VALUES (?1, ?2, 'V21 Bot', ?3, 'text', '{}', '{}', '{}')`,
		tenantID, botID, profileID); err != nil {
		t.Fatalf("insert v21 bot: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES (?1, ?2, 2)`,
		tenantID, sessionID); err != nil {
		t.Fatalf("insert v21 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload)
		 VALUES (?1, ?2, 1, 'session.created', '{}')`, tenantID, sessionID); err != nil {
		t.Fatalf("insert v21 event: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 21"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v21 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v22 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 22 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v22)", version, tenantSpec.version)
	}

	// The existing rows are intact.
	var (
		username string
		botName  string
		nextSeq  int64
		eventSeq int64
	)
	if err := db.QueryRow(ctx, `SELECT username FROM accounts WHERE tenant_id=?1 AND account_id=?2`, tenantID, accountID).Scan(&username); err != nil || username != "v21-owner" {
		t.Fatalf("v21 account = %q/%v", username, err)
	}
	if err := db.QueryRow(ctx, `SELECT name FROM bots WHERE tenant_id=?1 AND bot_id=?2`, tenantID, botID).Scan(&botName); err != nil || botName != "V21 Bot" {
		t.Fatalf("v21 bot = %q/%v", botName, err)
	}
	if err := db.QueryRow(ctx, `SELECT next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`, tenantID, sessionID).Scan(&nextSeq); err != nil || nextSeq != 2 {
		t.Fatalf("v21 session next_seq = %d/%v", nextSeq, err)
	}
	if err := db.QueryRow(ctx, `SELECT seq FROM events WHERE tenant_id=?1 AND session_id=?2`, tenantID, sessionID).Scan(&eventSeq); err != nil || eventSeq != 1 {
		t.Fatalf("v21 event seq = %d/%v", eventSeq, err)
	}

	// The new table is usable without a row: absent means defaults. An insert
	// that omits updated_at succeeds via the SQLite default and reads a real
	// microsecond timestamp.
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM board_channel_meta WHERE tenant_id=?1`, tenantID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("new table before insert = %d/%v", count, err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO board_channel_meta (tenant_id, channel, display_name) VALUES (?1, 'frontdesk', '前台')`,
		tenantID); err != nil {
		t.Fatalf("insert metadata with default updated_at: %v", err)
	}
	var (
		displayName string
		updatedAt   int64
		archived    sql.NullInt64
	)
	if err := db.QueryRow(ctx,
		`SELECT display_name, updated_at, archived_at FROM board_channel_meta
		  WHERE tenant_id=?1 AND channel='frontdesk'`, tenantID).
		Scan(&displayName, &updatedAt, &archived); err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	if displayName != "前台" || updatedAt <= 0 || archived.Valid {
		t.Fatalf("metadata = %q updated=%d archived=%v", displayName, updatedAt, archived)
	}

	// The ledger records v22 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
	var checksum string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 22`).Scan(&checksum); err != nil {
		t.Fatalf("v22 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[21]); checksum != want {
		t.Fatalf("v22 checksum = %s, want %s", checksum, want)
	}
}
