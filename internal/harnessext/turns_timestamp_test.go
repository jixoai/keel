package harnessext_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// TestStartTurnStampsUserMessageTimestamp pins issue #601 for product-initiated
// turns: the committed user.message payload carries the starter's clock in
// epoch milliseconds, so the timeline has a real committed time instead of 0
// or a seq fallback.
func TestStartTurnStampsUserMessageTimestamp(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "turn-timestamp.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "turn-timestamp"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	sqliteKernel, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatal(err)
	}
	k := kernel.New(sqliteKernel, kernel.Options{})
	starter := harnessext.NewTurnStarter(storeGate{st}, k, nil, testLogger())
	starter.Writes = st
	fixed := time.Date(2026, 12, 23, 10, 30, 0, 123_000_000, time.UTC)
	starter.Now = func() time.Time { return fixed }

	if _, err := starter.StartTurn(ctx, harnessext.StartTurnRequest{
		TenantID: tenant, SessionID: session, Text: "hello", RequestID: "ts-1",
	}); err != nil {
		t.Fatalf("start turn: %v", err)
	}
	events, err := st.LoadEvents(ctx, tenant, session, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind != store.EventUserMessage {
			continue
		}
		var payload struct {
			Timestamp int64 `json:"timestamp"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("decode user.message: %v", err)
		}
		if want := fixed.UnixMilli(); payload.Timestamp != want {
			t.Fatalf("user.message timestamp = %d, want %d", payload.Timestamp, want)
		}
		return
	}
	t.Fatal("no user.message committed")
}
