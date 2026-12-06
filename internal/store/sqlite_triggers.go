//go:build sqlite

package store

// Trigger catch-up cursor on the tenant file (tenant schema v10).
//
// trigger_state is one row per (tenant, trigger); it is the fact that survives a
// process restart so an interval/cron trigger can replay the window it missed.
// The upsert is monotonic in last_scheduled_at, the same rule as PostgreSQL's
// GREATEST(...) / CASE pair: a late writer (a slower fire or a replay) never
// moves the cursor backwards and never overwrites the status of a newer window.
// The row carries no secret: webhook HMAC keys live in the trigger
// spec/environment.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) loadTriggerState(ctx context.Context, tenantID uuid.UUID, triggerID string) (TriggerState, bool, error) {
	var (
		state      TriggerState
		scheduled  int64
		firedAt    int64
		status     string
		foundState bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		err := q.QueryRow(ctx,
			`SELECT last_scheduled_at, last_fired_at, last_status
			   FROM trigger_state
			  WHERE tenant_id = $1 AND trigger_id = $2`,
			tenantID.String(), triggerID).
			Scan(&scheduled, &firedAt, &status)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		state = TriggerState{
			TenantID:        tenantID,
			TriggerID:       triggerID,
			LastScheduledAt: microTime(scheduled),
			LastFiredAt:     microTime(firedAt),
			LastStatus:      status,
		}
		foundState = true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return TriggerState{}, false, nil
		}
		return TriggerState{}, false, fmt.Errorf("store: load trigger state: %w", err)
	}
	return state, foundState, nil
}

func (b *sqliteBackend) saveTriggerState(ctx context.Context, state TriggerState, lastFiredAt time.Time) error {
	scheduled := state.LastScheduledAt.UTC().UnixMicro()
	firedAt := lastFiredAt.UTC().UnixMicro()
	now := microsNow()
	return b.withTenantWrite(ctx, state.TenantID, func(tx *sqliteadapter.Tx) error {
		// The CASE arms mirror PostgreSQL's GREATEST/CASE upsert: the incoming
		// window wins only when it is at least as new as the stored one.
		_, err := tx.Exec(ctx,
			`INSERT INTO trigger_state
			     (tenant_id, trigger_id, last_scheduled_at, last_fired_at, last_status, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (tenant_id, trigger_id) DO UPDATE
			    SET last_scheduled_at = CASE
			            WHEN EXCLUDED.last_scheduled_at >= trigger_state.last_scheduled_at
			            THEN EXCLUDED.last_scheduled_at
			            ELSE trigger_state.last_scheduled_at
			        END,
			        last_fired_at = CASE
			            WHEN EXCLUDED.last_scheduled_at >= trigger_state.last_scheduled_at
			            THEN EXCLUDED.last_fired_at
			            ELSE trigger_state.last_fired_at
			        END,
			        last_status = CASE
			            WHEN EXCLUDED.last_scheduled_at >= trigger_state.last_scheduled_at
			            THEN EXCLUDED.last_status
			            ELSE trigger_state.last_status
			        END,
			        updated_at = $6`,
			state.TenantID.String(), state.TriggerID, scheduled, firedAt, state.LastStatus, now)
		if err != nil {
			return fmt.Errorf("store: save trigger state: %w", err)
		}
		return nil
	})
}
