package harnessapi

import (
	"context"
	"crypto/sha256"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// Shared test helpers that used to live in PG-only test files. After issue #749
// removed PostgreSQL they are kept here for the SQLite test suite.

func stringOf(value any) string {
	text, _ := value.(string)
	return text
}

// completeTestBlob creates a complete blob row for a tenant.
func completeTestBlob(t *testing.T, st *store.Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	raw := []byte("avatar-bytes-for-" + mime)
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], int64(len(raw)), mime, store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.AppendChunk(ctx, tenant, id, 0, raw); err != nil {
		t.Fatalf("append blob chunk: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	return id
}

// incompleteTestBlob reserves metadata for an upload but never marks it
// complete: the reference check must refuse it.
func incompleteTestBlob(t *testing.T, st *store.Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	raw := []byte("incomplete-bytes-for-" + mime)
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(context.Background(), tenant, uuid.New(), sum[:], int64(len(raw)), mime, store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create incomplete blob: %v", err)
	}
	return id
}

// openTestStore opens a fresh SQLite store for one test (SQLite is the only
// backend, issue #749).
func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	return openTestStoreWithConfig(t, store.Config{})
}

// openTestStoreWithConfig is openTestStore with the caller's store options.
func openTestStoreWithConfig(t *testing.T, cfg store.Config) *store.Store {
	t.Helper()
	ctx := context.Background()
	if cfg.Backend == "" {
		cfg.Backend = store.BackendSQLite
	}
	if cfg.DSN == "" {
		cfg.DSN = "sqlite:" + filepath.Join(t.TempDir(), "harnessapi.db")
	}
	st, err := store.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}
