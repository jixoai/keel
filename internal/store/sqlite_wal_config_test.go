//go:build sqlite

package store

import (
	"context"
	"path/filepath"
	"testing"
)

// TestSQLiteWALimitConfigReachesEveryFile pins the config plumbing: the control
// file and each tenant file carry the same resolved limit, including the
// default and the 0-disables switch.
func TestSQLiteWALimitConfigReachesEveryFile(t *testing.T) {
	ctx := context.Background()

	t.Run("explicit", func(t *testing.T) {
		limit := int64(128 << 10)
		st, err := Open(ctx, Config{
			Backend:        BackendSQLite,
			DSN:            "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
			SQLiteWALLimit: &limit,
		})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer st.Close()
		b := sqliteBackendOf(t, st)
		if got := b.control.WALimit(); got != limit {
			t.Fatalf("control wal_limit = %d, want %d", got, limit)
		}
		tenant, _ := mustCreateSQLiteScope(t, st)
		db, release, err := b.tenantDB(ctx, tenant)
		if err != nil {
			t.Fatalf("tenant db: %v", err)
		}
		got := db.WALimit()
		release()
		if got != limit {
			t.Fatalf("tenant wal_limit = %d, want %d", got, limit)
		}
	})

	t.Run("default", func(t *testing.T) {
		st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
		b := sqliteBackendOf(t, st)
		if got := b.control.WALimit(); got != 64<<20 {
			t.Fatalf("default wal_limit = %d, want 64 MiB", got)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		disabled := int64(0)
		st, err := Open(ctx, Config{
			Backend:        BackendSQLite,
			DSN:            "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
			SQLiteWALLimit: &disabled,
		})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer st.Close()
		b := sqliteBackendOf(t, st)
		if got := b.control.WALimit(); got != 0 {
			t.Fatalf("disabled wal_limit = %d, want 0", got)
		}
	})
}
