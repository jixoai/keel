package store

import (
	"context"

	"fmt"
	"time"

	"github.com/google/uuid"
)

// TriggerState is the durable catch-up cursor of one scheduled trigger. The
// trigger engine owns the semantics (which window was processed, why); this row
// is only the fact that survives a process restart.
//
// There is deliberately no secret here: webhook HMAC keys live in the trigger
// spec/environment and are never persisted with the cursor.
type TriggerState struct {
	TenantID        uuid.UUID
	TriggerID       string
	LastScheduledAt time.Time
	LastFiredAt     time.Time
	LastStatus      string
}

// LoadTriggerState reads one trigger's cursor. ok is false when the trigger has
// never processed a window (a fresh trigger must not catch up from zero).
func (s *Store) LoadTriggerState(ctx context.Context, tenantID uuid.UUID, triggerID string) (TriggerState, bool, error) {
	if tenantID == uuid.Nil || triggerID == "" {
		return TriggerState{}, false, fmt.Errorf("store: load trigger state: tenant and trigger id are required")
	}

	return s.sqlite.loadTriggerState(ctx, tenantID, triggerID)

}

// SaveTriggerState upserts one trigger's cursor. It is monotonic in
// last_scheduled_at: a late writer (a slower fire or a replay) never moves the
// cursor backwards, which keeps a second process from re-catching an older
// window.
func (s *Store) SaveTriggerState(ctx context.Context, state TriggerState) error {
	if state.TenantID == uuid.Nil || state.TriggerID == "" || state.LastScheduledAt.IsZero() {
		return fmt.Errorf("store: save trigger state: tenant, trigger id and last scheduled window are required")
	}
	lastFiredAt := state.LastFiredAt
	if lastFiredAt.IsZero() {
		lastFiredAt = time.Now().UTC()
	}

	return s.sqlite.saveTriggerState(ctx, state, lastFiredAt)

}
