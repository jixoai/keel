package store

// Durable plugin action tasks (change keel-plugin-runtime, capability
// plugin-action-tasks). One row per logical mutating plugin call; the state
// machine is pending → running (leased) → succeeded | failed | unknown.
//
// The row lives in the tenant schema on both dialects. PostgreSQL implements
// the single-winner claim with FOR UPDATE SKIP LOCKED; SQLite uses the tenant
// file's BEGIN IMMEDIATE (sqlite_plugin_actions.go). Duplicate enqueue is
// resolved by the unique (tenant, plugin, method, idempotency_key) index and a
// payload fingerprint comparison, so a key reused for a different payload is a
// typed conflict instead of a replayed success.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store/storage"
)

// Plugin action task states. The store treats them as opaque strings but
// validates the transitions it owns.
const (
	PluginActionPending   = "pending"
	PluginActionRunning   = "running"
	PluginActionSucceeded = "succeeded"
	PluginActionFailed    = "failed"
	PluginActionUnknown   = "unknown"
)

// Typed store errors. The pluginaction adapter maps them to its contract.
var (
	// ErrPluginActionNotFound means the task does not exist for the tenant.
	ErrPluginActionNotFound = errors.New("store: plugin action task not found")
	// ErrPluginActionConflict means the idempotency key belongs to a different
	// payload.
	ErrPluginActionConflict = errors.New("store: plugin action idempotency conflict")
	// ErrPluginActionNotOwned means a lease-scoped transition named a stale or
	// foreign owner.
	ErrPluginActionNotOwned = errors.New("store: plugin action task is not owned by this lease")
	// ErrPluginActionWrongState means a transition was attempted from a state
	// that does not allow it.
	ErrPluginActionWrongState = errors.New("store: plugin action task is in the wrong state")
)

// PluginActionTaskRow is one durable action task.
type PluginActionTaskRow struct {
	ID             uuid.UUID
	TenantID       uuid.UUID
	PluginID       string
	Method         string
	Capability     string
	IdempotencyKey string
	Payload        json.RawMessage
	PayloadSHA256  string
	RetrySafe      bool
	State          string
	Attempts       int
	LeaseOwner     string
	LeaseExpiresAt *time.Time
	Result         json.RawMessage
	ErrorCode      string
	ErrorMessage   string
	PreviousOwner  string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	SettledAt      *time.Time
}

const pluginActionColumns = `id, tenant_id, plugin_id, method, capability, idempotency_key,
	payload, payload_sha256, retry_safe, state, attempts, COALESCE(lease_owner, ''),
	lease_expires_at, result, error_code, error_message, previous_owner, created_at, updated_at,
	settled_at`

// pluginActionColumnsQualified is the same projection for a query that joins
// another relation (the claim's UPDATE ... FROM candidate). PostgreSQL resolves
// an unqualified RETURNING name against every relation in scope, so `id` alone
// is ambiguous between the task table and the candidate CTE (SQLSTATE 42702).
const pluginActionColumnsQualified = `t.id, t.tenant_id, t.plugin_id, t.method, t.capability,
	t.idempotency_key, t.payload, t.payload_sha256, t.retry_safe, t.state, t.attempts,
	COALESCE(t.lease_owner, ''), t.lease_expires_at, t.result, t.error_code, t.error_message,
	t.previous_owner, t.created_at, t.updated_at, t.settled_at`

func scanPluginAction(row storage.Row) (PluginActionTaskRow, error) {
	var (
		out       PluginActionTaskRow
		payload   []byte
		result    []byte
		lease     *time.Time
		settledAt *time.Time
	)
	if err := row.Scan(&out.ID, &out.TenantID, &out.PluginID, &out.Method, &out.Capability,
		&out.IdempotencyKey, &payload, &out.PayloadSHA256, &out.RetrySafe, &out.State,
		&out.Attempts, &out.LeaseOwner, &lease, &result, &out.ErrorCode, &out.ErrorMessage,
		&out.PreviousOwner, &out.CreatedAt, &out.UpdatedAt, &settledAt); err != nil {
		return PluginActionTaskRow{}, err
	}
	out.Payload = payload
	out.Result = result
	out.LeaseExpiresAt = lease
	out.SettledAt = settledAt
	return out, nil
}

// EnqueuePluginAction persists a task idempotently. created=false returns the
// stored row; a different payload fingerprint for the same key is
// ErrPluginActionConflict.
func (s *Store) EnqueuePluginAction(ctx context.Context, row PluginActionTaskRow) (PluginActionTaskRow, bool, error) {

	return s.sqlite.enqueuePluginAction(ctx, row)

}

// GetPluginAction reads one tenant-scoped task.
func (s *Store) GetPluginAction(ctx context.Context, tenantID, taskID uuid.UUID) (PluginActionTaskRow, error) {

	return s.sqlite.getPluginAction(ctx, tenantID, taskID)

}

// ClaimPluginAction leases one pending task. ONE row is returned at most; a
// concurrent dispatcher receives none.
func (s *Store) ClaimPluginAction(ctx context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (PluginActionTaskRow, bool, error) {

	return s.sqlite.claimPluginAction(ctx, tenantID, owner, lease)

}

// RenewPluginAction extends a live lease. false means the lease is no longer
// owned (expired or taken over).
func (s *Store) RenewPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error) {

	return s.sqlite.renewPluginAction(ctx, tenantID, taskID, owner, lease)

}

// SettlePluginAction moves running→succeeded/failed for the current owner.
func (s *Store) SettlePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner, state string, result json.RawMessage, code, message string) (bool, error) {

	return s.sqlite.settlePluginAction(ctx, tenantID, taskID, owner, state, result, code, message)

}

// MarkPluginActionUnknown moves running→unknown for the current owner.
func (s *Store) MarkPluginActionUnknown(ctx context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error) {

	return s.sqlite.markPluginActionUnknown(ctx, tenantID, taskID, owner, reason)

}

// RetryPluginAction consumes the lease: attempts below the budget return the
// task to pending, otherwise it fails with attempts_exhausted.
func (s *Store) RetryPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (PluginActionTaskRow, error) {

	return s.sqlite.retryPluginAction(ctx, tenantID, taskID, owner, maxAttempts)

}

// RequeueUnknownPluginAction settles an unknown task the plugin has no record
// of. A retry-safe task under the budget returns to pending; otherwise it
// fails with attempts_exhausted or outcome_unknown.
func (s *Store) RequeueUnknownPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (PluginActionTaskRow, error) {

	return s.sqlite.requeueUnknownPluginAction(ctx, tenantID, taskID, maxAttempts)

}

// ResolvePluginAction settles an unknown task from the plugin's stored result.
func (s *Store) ResolvePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, state string, result json.RawMessage, code, message string) (PluginActionTaskRow, error) {

	return s.sqlite.resolvePluginAction(ctx, tenantID, taskID, state, result, code, message)

}

// FailPluginAction moves any non-terminal task to failed.
func (s *Store) FailPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, code, message string) (PluginActionTaskRow, error) {

	return s.sqlite.failPluginAction(ctx, tenantID, taskID, code, message)

}

// ExpirePluginActionLeases moves every expired running task to unknown. The
// previous owner is retained for audit; a task never returns directly to
// pending from an expired lease.
func (s *Store) ExpirePluginActionLeases(ctx context.Context, tenantID uuid.UUID, now time.Time) ([]PluginActionTaskRow, error) {

	return s.sqlite.expirePluginActionLeases(ctx, tenantID, now)

}

// RecoverRunningPluginActions marks every running task unknown at startup.
// A kernel restart proves the previous dispatcher is gone, so a lease that is
// still inside its expiry window is not a live owner: waiting for it would
// strand the task for the full lease duration. The previous owner is retained
// for audit; the plugin's durable idempotency record settles the task.
func (s *Store) RecoverRunningPluginActions(ctx context.Context, tenantID uuid.UUID, reason string) ([]PluginActionTaskRow, error) {

	return s.sqlite.recoverRunningPluginActions(ctx, tenantID, reason)

}

// ListPluginActionsByState returns one state's tasks, oldest first.
func (s *Store) ListPluginActionsByState(ctx context.Context, tenantID uuid.UUID, state string, limit int) ([]PluginActionTaskRow, error) {

	return s.sqlite.listPluginActionsByState(ctx, tenantID, state, limit)

}

// ListPluginActions returns the tenant's newest tasks.
func (s *Store) ListPluginActions(ctx context.Context, tenantID uuid.UUID, limit int) ([]PluginActionTaskRow, error) {

	return s.sqlite.listPluginActions(ctx, tenantID, limit)

}

func collectPluginActions(rows storage.Rows) ([]PluginActionTaskRow, error) {
	var out []PluginActionTaskRow
	for rows.Next() {
		row, err := scanPluginAction(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan plugin action: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func messageOrReason(reason string) string {
	if reason == "" {
		return "the plugin reported an unknown outcome"
	}
	return reason
}
