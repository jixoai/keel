//go:build sqlite

package wiring

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// TestNewRejectsSQLiteBeforeBuildingAPlacementStore pins the PostgreSQL-only
// gate: placement's SQL and advisory locks have no SQLite implementation, so
// wiring refuses a control database that cannot provide a cross-process lease
// at construction with ErrUnsupported instead of failing per statement (or
// running PostgreSQL SQL on SQLite).
func TestNewRejectsSQLiteBeforeBuildingAPlacementStore(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)

	_, err = New(Config{Store: st, Kernel: nopCommitter{}, WorkerID: "sqlite-gate"})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("wiring over SQLite = %v, want storage.ErrUnsupported", err)
	}
}
