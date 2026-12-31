package httpapi

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

// openHTTPAPIStore opens a dedicated SQLite control file per test. Issue #749
// removed PostgreSQL and the KEEL_TEST_DSN gate: every store-backed httpapi
// test now runs against its own temporary file, so packages never share a
// database and a plain `go test ./...` is complete.
func openHTTPAPIStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "httpapi.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}
