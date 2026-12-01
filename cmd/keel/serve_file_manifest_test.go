//go:build sqlite

package main

// The file manifest used to be constructed from a PostgreSQL pool handle, which is nil on the
// SQLite backend. This test is the constructor-level proof that the serve
// wiring now hands the store adapter to fileplugin and the manifest works on a
// SQLite tenant file.

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/store"
)

func TestNewFileServiceWiresSQLiteManifest(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	if st.PoolForTest() != nil {
		t.Fatal("SQLite store exposes a pool; this test is not exercising the nil-pool path")
	}
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "serve-file-manifest"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	fileStore, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatalf("open layerfs: %v", err)
	}
	t.Cleanup(func() { _ = fileStore.Close() })

	service, err := newFileService(st, nil, fileStore, slog.Default(), nil, nil)
	if err != nil {
		t.Fatalf("newFileService over SQLite: %v", err)
	}
	fileHash := layerfs.HashBytes([]byte("hello"))
	if err := service.Manifest().Upsert(ctx, tenant, session, []fileplugin.Entry{{
		Path:       "note.txt",
		Hash:       fileHash,
		Mode:       0o644,
		Size:       5,
		UpdatedSeq: 2,
	}}); err != nil {
		t.Fatalf("upsert through the serve manifest: %v", err)
	}
	got, ok, err := service.Manifest().Get(ctx, tenant, session, "note.txt")
	if err != nil || !ok || got.Hash != fileHash || got.Size != 5 {
		t.Fatalf("get through the serve manifest = %+v ok=%v err=%v", got, ok, err)
	}
	tree := layerfs.HashBytes([]byte("tree"))
	if err := service.Manifest().PutSnapshot(ctx, tenant, session, 2, tree); err != nil {
		t.Fatalf("put snapshot through the serve manifest: %v", err)
	}
	if stored, ok, err := service.Manifest().Snapshot(ctx, tenant, session, 2); err != nil || !ok || stored != tree {
		t.Fatalf("snapshot through the serve manifest = %s ok=%v err=%v", stored, ok, err)
	}
}
