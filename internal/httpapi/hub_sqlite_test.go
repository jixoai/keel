package httpapi

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// TestHubRunSkipsSQLiteListener proves the SSE hub does not try to acquire a
// nil pgx connection on SQLite; wakeups come from the cdc/queue watcher.
func TestHubRunSkipsSQLiteListener(t *testing.T) {
	st, err := store.Open(context.Background(), store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open SQLite store: %v", err)
	}
	t.Cleanup(st.Close)
	hub := NewHub(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	go func() {
		hub.Run(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Hub.Run did not return immediately on SQLite")
	}
	if !hub.LocalWakeups() {
		t.Fatal("SQLite hub did not select the in-process wakeup source")
	}
	tenantID, sessionID := uuid.New(), uuid.New()
	if err := st.CreateTenant(context.Background(), tenantID, "hub-sqlite"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(context.Background(), tenantID, sessionID); err != nil {
		t.Fatalf("create session: %v", err)
	}
	wake, cancel := hub.Subscribe(tenantID, sessionID)
	defer cancel()
	if _, err := st.AppendEvent(context.Background(), tenantID, sessionID, "test.hub", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append event: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("SQLite cdc/queue wakeup did not reach the hub subscriber")
	}
}
