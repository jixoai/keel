//go:build !keel_board_sqlite

package boardintegration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDefaultBuildRefusesSQLiteBeforeFile pins the packaging contract: the
// default PostgreSQL binary has no SQLite adapter, and selecting it fails with
// the typed ErrSQLiteNotCompiled before any file is created. It never silently falls
// back to PostgreSQL or memory.
func TestDefaultBuildRefusesSQLiteBeforeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-compiled.db")
	_, err := New(context.Background(), Options{
		Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: path,
	})
	if !errors.Is(err, ErrSQLiteNotCompiled) {
		t.Fatalf("default-build SQLite error = %v, want ErrSQLiteNotCompiled", err)
	}
	if !strings.Contains(err.Error(), "keel_board_sqlite") {
		t.Fatalf("default-build SQLite error = %v, want the build tag named", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("default-build SQLite selection created a file: stat err = %v", statErr)
	}
}
