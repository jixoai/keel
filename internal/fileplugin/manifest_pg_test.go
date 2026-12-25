package fileplugin_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/fileplugin/conformance"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/store"
)

// openPostgresManifestStore opens the shared test database. The durable tables
// are created by the store's own migration (internal/store/schema.sql is the
// single schema owner), so this test is the real PostgreSQL conformance run.
func openPostgresManifestStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 8, MinConns: 1})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func cleanupManifestTenants(t *testing.T, st *store.Store, tenants []uuid.UUID) {
	t.Helper()
	if len(tenants) == 0 {
		return
	}
	pool := st.PoolForTest()
	if pool == nil {
		t.Fatal("PostgreSQL store has no pool")
	}
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM file_manifest WHERE tenant_id = ANY($1)`, tenants); err != nil {
		t.Fatalf("clean file manifest: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM session_snapshot WHERE tenant_id = ANY($1)`, tenants); err != nil {
		t.Fatalf("clean session snapshot: %v", err)
	}
}

// TestPostgresManifestConformance runs the shared manifest contract against the
// real PostgreSQL schema.
func TestPostgresManifestConformance(t *testing.T) {
	st := openPostgresManifestStore(t)
	used := conformance.Run(t, func(t *testing.T) fileplugin.Manifest {
		manifest, err := fileplugin.NewStoreManifest(st)
		if err != nil {
			t.Fatalf("store manifest: %v", err)
		}
		return manifest
	})
	cleanupManifestTenants(t, st, used)
}

// TestPostgresFileManifestColumns pins the durable column mapping the adapter
// relies on: integer mode, bigint size/seq, NULL last_task_id for an empty
// attribution and a server-side updated_at/created_at timestamp.
func TestPostgresFileManifestColumns(t *testing.T) {
	st := openPostgresManifestStore(t)
	manifest, err := fileplugin.NewStoreManifest(st)
	if err != nil {
		t.Fatalf("store manifest: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	t.Cleanup(func() { cleanupManifestTenants(t, st, []uuid.UUID{tenant}) })
	ctx := context.Background()
	fileHash := layerfs.HashBytes([]byte("payload"))
	started := time.Now().Add(-time.Minute)
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{{
		Path:       "dir/file.txt",
		Hash:       fileHash,
		Mode:       0o600,
		Size:       7,
		UpdatedSeq: 42,
	}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	var (
		mode       int32
		size, seq  int64
		lastTaskID *string
		updatedAt  time.Time
	)
	if err := st.PoolForTest().QueryRow(ctx, `
		SELECT mode, size, updated_seq, last_task_id, updated_at
		FROM file_manifest
		WHERE tenant_id = $1 AND session_id = $2 AND path = 'dir/file.txt'`,
		tenant, session).Scan(&mode, &size, &seq, &lastTaskID, &updatedAt); err != nil {
		t.Fatalf("read raw manifest row: %v", err)
	}
	if mode != 0o600 || size != 7 || seq != 42 {
		t.Fatalf("raw manifest row = mode=%d size=%d seq=%d", mode, size, seq)
	}
	if lastTaskID != nil {
		t.Fatalf("last_task_id = %q, want NULL for an empty attribution", *lastTaskID)
	}
	if updatedAt.Before(started) {
		t.Fatalf("updated_at = %s, want a fresh server timestamp", updatedAt)
	}

	tree := layerfs.HashBytes([]byte("tree"))
	if err := manifest.PutSnapshot(ctx, tenant, session, 42, tree); err != nil {
		t.Fatalf("put snapshot: %v", err)
	}
	var createdAt time.Time
	if err := st.PoolForTest().QueryRow(ctx, `
		SELECT created_at FROM session_snapshot
		WHERE tenant_id = $1 AND session_id = $2 AND seq = 42`,
		tenant, session).Scan(&createdAt); err != nil {
		t.Fatalf("read raw snapshot row: %v", err)
	}
	if createdAt.Before(started) {
		t.Fatalf("created_at = %s, want a fresh server timestamp", createdAt)
	}
}
