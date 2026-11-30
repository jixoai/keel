//go:build sqlite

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
// nil pgx connection on SQLite; wakeups come from the in-process store bus.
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
	wake, cancel := hub.Subscribe(tenantID, sessionID)
	defer cancel()
	st.PublishSessionEvent(tenantID, sessionID, 1)
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("in-process SQLite wakeup did not reach the hub subscriber")
	}
}
