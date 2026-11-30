//go:build !sqlite

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSQLiteBackendRefusedWithoutBuildTag pins the default binary's behavior:
// selecting SQLite must fail with a typed error that names the missing build
// tag, and must not create the file. This is the fail-closed counterpart of the
// `sqlite` build tag that keeps the PostgreSQL artifact under its size gate.
func TestSQLiteBackendRefusedWithoutBuildTag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-created.db")
	_, err := Open(context.Background(), Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("Open(SQLite) = %v, want ErrBackendUnsupported", err)
	}
	if !strings.Contains(err.Error(), "-tags sqlite") {
		t.Fatalf("error does not name the build tag: %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("refused open created %s (stat error %v)", path, statErr)
	}
}

// TestListInitializedTenantIDsRefusedWithoutSQLite pins the default build's
// fail-closed catalog seam: the kernel's global claim fan-out is SQLite-only.
func TestListInitializedTenantIDsRefusedWithoutSQLite(t *testing.T) {
	var st Store
	if _, err := st.ListInitializedTenantIDs(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ListInitializedTenantIDs = %v, want ErrUnsupported", err)
	}
}
