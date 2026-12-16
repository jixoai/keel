package sqliteadapter

// Tenant schema v30 adds explicit identity-document blob references
// (jixoai/keel#139) and backfills existing Project logo / Bot avatar rows.
// This test pins the v29 -> v30 upgrade: the table and blob index arrive, the
// pre-upgrade rows survive, materialized references gain resource_blobs rows,
// and a legacy dangling reference (a fileId with no blob row) writes no row.

import (
	"context"
	"database/sql"
	"testing"
)

func TestTenantSchemaUpgradesFromV29ToV30(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 29, "v29.db")
	ctx := context.Background()

	const (
		projectID      = "11111111-1111-1111-1111-111111111111"
		danglingID     = "22222222-2222-2222-2222-222222222222"
		danglingFileID = "33333333-3333-3333-3333-333333333333"
		botID          = "bot-v29"
	)
	logoBlob := "44444444-4444-4444-4444-444444444444"
	avatarBlob := "55555555-5555-5555-5555-555555555555"

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for i, blobID := range []string{logoBlob, avatarBlob} {
		sha := make([]byte, 32)
		sha[0] = byte(i + 1)
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO blobs
			    (tenant_id, blob_id, sha256, size, mime, storage_kind, lane_class, ref_count, complete)
			 VALUES (?1, ?2, ?3, 4, 'image/png', 1, 1, 0, 1)`,
			tenantID, blobID, sha); err != nil {
			t.Fatalf("seed blob %s: %v", blobID, err)
		}
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO projects (tenant_id, project_id, name, logo) VALUES (?1, ?2, 'Logo Project', ?3)`,
		tenantID, projectID, `{"fileId":"`+logoBlob+`"}`); err != nil {
		t.Fatalf("seed logo project: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO projects (tenant_id, project_id, name, logo) VALUES (?1, ?2, 'Dangling Project', ?3)`,
		tenantID, danglingID, `{"fileId":"`+danglingFileID+`"}`); err != nil {
		t.Fatalf("seed dangling project: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO bots (tenant_id, bot_id, name, profile_id, model_kind, default_model, avatar)
		 VALUES (?1, ?2, 'Avatar Bot', ?3, 'text', '{"providerId":"p","modelId":"m"}', ?4)`,
		tenantID, botID, projectID, `{"kind":"image","fileId":"`+avatarBlob+`"}`); err != nil {
		t.Fatalf("seed avatar bot: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v29 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v30 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 30 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v30)", version, tenantSpec.version)
	}
	var tables int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='resource_blobs'`).Scan(&tables); err != nil || tables != 1 {
		t.Fatalf("table resource_blobs after v30 = %d/%v", tables, err)
	}
	var indexes int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='index' AND name='resource_blobs_by_blob'`).Scan(&indexes); err != nil || indexes != 1 {
		t.Fatalf("index resource_blobs_by_blob after v30 = %d/%v", indexes, err)
	}
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&state); err != nil {
		t.Fatalf("v29 session lost: %v", err)
	}
	if state != "active" {
		t.Fatalf("v29 session state = %q", state)
	}

	// Backfill maps the current identity rows to explicit resource references
	// and skips a fileId without a materialized blob.
	checks := []struct {
		resourceType string
		resourceID   string
		blobID       string
	}{
		{"project", projectID, logoBlob},
		{"bot", botID, avatarBlob},
	}
	for _, want := range checks {
		var got string
		if err := db.QueryRow(ctx,
			`SELECT blob_id FROM resource_blobs
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3`,
			tenantID, want.resourceType, want.resourceID).Scan(&got); err != nil {
			t.Fatalf("backfilled resource_blobs row %s/%s: %v", want.resourceType, want.resourceID, err)
		}
		if got != want.blobID {
			t.Fatalf("backfilled %s/%s blob = %q, want %q", want.resourceType, want.resourceID, got, want.blobID)
		}
	}
	var rows int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM resource_blobs`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("resource_blobs rows after backfill = %d, want 2 (dangling project skipped)", rows)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 30`).Scan(&stored); err != nil {
		t.Fatalf("v30 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[29]); stored != want {
		t.Fatalf("v30 checksum = %s, want %s", stored, want)
	}
}
