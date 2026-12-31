package servicehost

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

// openServicehostStore opens a dedicated SQLite control file per test (issue
// #749: SQLite is the only engine; the former KEEL_TEST_DSN gate is gone).
func openServicehostStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "servicehost.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}
