//go:build sqlite

package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteAppendEventWaitsForCoordinatorSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-append-block.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	hold, err := backend.writer.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := st.AppendEventDedup(ctx, tenant, session, "coordinator.test", map[string]string{"blocked": "yes"}, "blocked-key")
		done <- err
	}()
	select {
	case err := <-done:
		hold()
		t.Fatalf("append did not queue behind the held slot: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	hold()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("append after slot release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("append did not proceed after slot release")
	}
}
