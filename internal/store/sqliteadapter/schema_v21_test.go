package sqliteadapter

// Tenant schema v21 adds the Bot media model document (change
// keel-bot-media-models, jixoai/keel#133 PR1). This test pins the v20 -> v21
// upgrade: an official v20 file keeps its bots row and every column value,
// including the v20 identity facts (default_reasoning and avatar), the new
// media_models column arrives with the '{}' default (so an old Bot reads "no
// media model"), the tenant guard still refuses a foreign row, and the
// migration ledger records v21.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestTenantSchemaUpgradesFromV20ToV21(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v20.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:20] {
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
		tenantID  = "00000000-0000-0000-0000-000000000021"
		foreign   = "00000000-0000-0000-0000-0000000000f1"
		accountID = "00000000-0000-0000-0000-0000000000a1"
		roleID    = "00000000-0000-0000-0000-0000000000b1"
		profileID = "00000000-0000-0000-0000-0000000000c1"
		botID     = "v20-bot"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO accounts (tenant_id, account_id, username, display_name, kind)
		 VALUES (?1, ?2, 'v20-owner', 'V20 Owner', 'bot')`, tenantID, accountID); err != nil {
		t.Fatalf("insert v20 account: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO roles (tenant_id, role_id, name) VALUES (?1, ?2, 'V20 Role')`,
		tenantID, roleID); err != nil {
		t.Fatalf("insert v20 role: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id)
		 VALUES (?1, ?2, ?3, ?4)`, tenantID, profileID, accountID, roleID); err != nil {
		t.Fatalf("insert v20 profile: %v", err)
	}
	// A v20 row carries the identity facts v20 introduced; the upgrade must
	// keep both untouched while adding media_models.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO bots (tenant_id, bot_id, name, profile_id, model_kind, default_model,
		                   default_reasoning, avatar, harness)
		 VALUES (?1, ?2, 'V20 Bot', ?3, 'text', '{"providerId":"p","modelId":"m"}',
		         'high', '{"kind":"text","text":"K","preset":0}', '{}')`,
		tenantID, botID, profileID); err != nil {
		t.Fatalf("insert v20 bot: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 20"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v20 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v21 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 21 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v21)", version, tenantSpec.version)
	}

	// The v20 row survived with its identity facts and the new column reads the
	// empty document.
	var (
		name       string
		defaultMdl string
		reasoning  string
		avatar     string
		harness    string
		media      string
	)
	if err := db.QueryRow(ctx,
		`SELECT name, default_model, default_reasoning, avatar, harness, media_models FROM bots
		  WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID).
		Scan(&name, &defaultMdl, &reasoning, &avatar, &harness, &media); err != nil {
		t.Fatalf("read upgraded bot: %v", err)
	}
	if name != "V20 Bot" || defaultMdl != `{"providerId":"p","modelId":"m"}` || harness != "{}" {
		t.Fatalf("v20 bot row changed: name=%q default=%q harness=%q", name, defaultMdl, harness)
	}
	if reasoning != "high" || avatar != `{"kind":"text","text":"K","preset":0}` {
		t.Fatalf("v20 identity facts changed: reasoning=%q avatar=%q", reasoning, avatar)
	}
	if media != "{}" {
		t.Fatalf("upgraded media_models = %q, want {}", media)
	}

	// The tenant guard still refuses a row pinned to another tenant: the guard
	// is file-bound, so a foreign bots row (same handle, foreign tenant id) is
	// rejected by the BEFORE INSERT trigger before SQLite's composite FK runs.
	if _, err := db.Exec(ctx,
		`INSERT INTO bots (tenant_id, bot_id, name, profile_id, model_kind, default_model, harness, media_models)
		 VALUES (?1, ?2, 'Foreign', ?3, 'text', '{}', '{}', '{"image":{"providerId":"x","modelId":"y"}}')`,
		foreign, "bot-foreign", profileID); err == nil {
		t.Fatal("the tenant guard allowed a foreign-tenant bots row")
	} else if !strings.Contains(err.Error(), tenantGuardRejectPrefix) {
		t.Fatalf("foreign bots insert failed for another reason: %v", err)
	}

	// The store can update the upgraded row's media document in place.
	if _, err := db.Exec(ctx,
		`UPDATE bots SET media_models = '{"video":{"providerId":"vid","modelId":"vid-1"}}'
		  WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID); err != nil {
		t.Fatalf("write media on upgraded row: %v", err)
	}
	if err := db.QueryRow(ctx,
		`SELECT media_models FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`, tenantID, botID).
		Scan(&media); err != nil {
		t.Fatal(err)
	}
	if media != `{"video":{"providerId":"vid","modelId":"vid-1"}}` {
		t.Fatalf("written media = %q", media)
	}

	// The ledger records v21 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
	var checksum string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 21`).Scan(&checksum); err != nil {
		t.Fatalf("v21 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[20]); checksum != want {
		t.Fatalf("v21 checksum = %s, want %s", checksum, want)
	}
}
