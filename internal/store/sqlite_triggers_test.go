//go:build sqlite

package store

// The scheduled-trigger catch-up cursor on the tenant file: one row per
// (tenant, trigger), monotonic in last_scheduled_at, isolated per tenant, and
// durable across a reopen.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteTriggerStateCursor(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "triggers.db")
	st := openSQLiteTestStore(t, path)
	tenant, _ := mustCreateSQLiteScope(t, st)
	triggerID := "e2e.tick"

	// A fresh trigger has no cursor: catch-up must not start from zero.
	if _, found, err := st.LoadTriggerState(ctx, tenant, triggerID); err != nil || found {
		t.Fatalf("fresh load = found=%v err=%v", found, err)
	}

	window1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	fired1 := window1.Add(time.Minute)
	state1 := TriggerState{
		TenantID: tenant, TriggerID: triggerID,
		LastScheduledAt: window1, LastFiredAt: fired1, LastStatus: "fired",
	}
	if err := st.SaveTriggerState(ctx, state1); err != nil {
		t.Fatalf("save first window: %v", err)
	}
	loaded, found, err := st.LoadTriggerState(ctx, tenant, triggerID)
	if err != nil || !found {
		t.Fatalf("load first window = found=%v err=%v", found, err)
	}
	if !loaded.LastScheduledAt.Equal(window1) || !loaded.LastFiredAt.Equal(fired1) || loaded.LastStatus != "fired" {
		t.Fatalf("loaded first window = %+v", loaded)
	}

	// A newer window advances the cursor and the status.
	window2 := window1.Add(time.Hour)
	fired2 := window2.Add(2 * time.Minute)
	if err := st.SaveTriggerState(ctx, TriggerState{
		TenantID: tenant, TriggerID: triggerID,
		LastScheduledAt: window2, LastFiredAt: fired2, LastStatus: "skipped",
	}); err != nil {
		t.Fatalf("save newer window: %v", err)
	}
	loaded, found, err = st.LoadTriggerState(ctx, tenant, triggerID)
	if err != nil || !found {
		t.Fatalf("load newer window = found=%v err=%v", found, err)
	}
	if !loaded.LastScheduledAt.Equal(window2) || !loaded.LastFiredAt.Equal(fired2) || loaded.LastStatus != "skipped" {
		t.Fatalf("loaded newer window = %+v", loaded)
	}

	// A late writer of an older window must not move the cursor backwards nor
	// overwrite the newer status/fire time.
	if err := st.SaveTriggerState(ctx, TriggerState{
		TenantID: tenant, TriggerID: triggerID,
		LastScheduledAt: window1, LastFiredAt: fired1, LastStatus: "failed",
	}); err != nil {
		t.Fatalf("save stale window: %v", err)
	}
	loaded, found, err = st.LoadTriggerState(ctx, tenant, triggerID)
	if err != nil || !found {
		t.Fatalf("load after stale write = found=%v err=%v", found, err)
	}
	if !loaded.LastScheduledAt.Equal(window2) || !loaded.LastFiredAt.Equal(fired2) || loaded.LastStatus != "skipped" {
		t.Fatalf("stale write moved the cursor: %+v", loaded)
	}

	// An equal window refreshes the fire time and status (>= rule, not >).
	fired3 := window2.Add(5 * time.Minute)
	if err := st.SaveTriggerState(ctx, TriggerState{
		TenantID: tenant, TriggerID: triggerID,
		LastScheduledAt: window2, LastFiredAt: fired3, LastStatus: "fired",
	}); err != nil {
		t.Fatalf("save equal window: %v", err)
	}
	loaded, _, err = st.LoadTriggerState(ctx, tenant, triggerID)
	if err != nil {
		t.Fatalf("load after equal write: %v", err)
	}
	if !loaded.LastFiredAt.Equal(fired3) || loaded.LastStatus != "fired" {
		t.Fatalf("equal window did not refresh: %+v", loaded)
	}

	// Isolation: another trigger id and another tenant read their own (empty)
	// cursor.
	if _, found, err := st.LoadTriggerState(ctx, tenant, "other.trigger"); err != nil || found {
		t.Fatalf("other trigger = found=%v err=%v", found, err)
	}
	if _, found, err := st.LoadTriggerState(ctx, uuid.New(), triggerID); err != nil || found {
		t.Fatalf("foreign tenant = found=%v err=%v", found, err)
	}

	// The cursor is durable across a reopen of the same store files.
	st.Close()
	reopened := openSQLiteTestStore(t, path)
	defer reopened.Close()
	loaded, found, err = reopened.LoadTriggerState(ctx, tenant, triggerID)
	if err != nil || !found || !loaded.LastScheduledAt.Equal(window2) {
		t.Fatalf("after reopen = %+v found=%v err=%v", loaded, found, err)
	}

	// A missing required field is refused before any write.
	if err := reopened.SaveTriggerState(ctx, TriggerState{TenantID: tenant, TriggerID: triggerID}); err == nil {
		t.Fatal("save without a scheduled window was accepted")
	}
	if err := reopened.SaveTriggerState(ctx, TriggerState{TriggerID: triggerID, LastScheduledAt: window2}); err == nil {
		t.Fatal("save without a tenant was accepted")
	}
}
