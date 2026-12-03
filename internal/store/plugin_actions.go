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
	if s.sqlite != nil {
		return s.sqlite.enqueuePluginAction(ctx, row)
	}
	if len(row.Payload) == 0 {
		row.Payload = json.RawMessage(`{}`)
	}
	if row.State == "" {
		row.State = PluginActionPending
	}
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO plugin_action_tasks
		 (id, tenant_id, plugin_id, method, capability, idempotency_key, payload, payload_sha256,
		  retry_safe, state, attempts, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,0,now(),now())
		 ON CONFLICT (tenant_id, plugin_id, method, idempotency_key) DO NOTHING`,
		row.ID, row.TenantID, row.PluginID, row.Method, row.Capability, row.IdempotencyKey,
		row.Payload, row.PayloadSHA256, row.RetrySafe, row.State)
	if err != nil {
		return PluginActionTaskRow{}, false, fmt.Errorf("store: enqueue plugin action: %w", err)
	}
	if tag.RowsAffected() == 1 {
		stored, err := s.GetPluginAction(ctx, row.TenantID, row.ID)
		return stored, true, err
	}
	existing, err := s.getPluginActionByKey(ctx, row.TenantID, row.PluginID, row.Method, row.IdempotencyKey)
	if err != nil {
		return PluginActionTaskRow{}, false, err
	}
	if existing.PayloadSHA256 != row.PayloadSHA256 {
		return PluginActionTaskRow{}, false, fmt.Errorf("%w: key %q", ErrPluginActionConflict, row.IdempotencyKey)
	}
	return existing, false, nil
}

// GetPluginAction reads one tenant-scoped task.
func (s *Store) GetPluginAction(ctx context.Context, tenantID, taskID uuid.UUID) (PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.getPluginAction(ctx, tenantID, taskID)
	}
	row, err := scanPluginAction(s.pool.QueryRow(ctx,
		`SELECT `+pluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1 AND id=$2`, tenantID, taskID))
	if errors.Is(err, ErrNotFound) {
		return PluginActionTaskRow{}, ErrPluginActionNotFound
	}
	if err != nil {
		return PluginActionTaskRow{}, fmt.Errorf("store: get plugin action: %w", err)
	}
	return row, nil
}

func (s *Store) getPluginActionByKey(ctx context.Context, tenantID uuid.UUID, pluginID, method, key string) (PluginActionTaskRow, error) {
	row, err := scanPluginAction(s.pool.QueryRow(ctx,
		`SELECT `+pluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1 AND plugin_id=$2 AND method=$3 AND idempotency_key=$4`,
		tenantID, pluginID, method, key))
	if errors.Is(err, ErrNotFound) {
		return PluginActionTaskRow{}, ErrPluginActionNotFound
	}
	if err != nil {
		return PluginActionTaskRow{}, fmt.Errorf("store: get plugin action by key: %w", err)
	}
	return row, nil
}

// ClaimPluginAction leases one pending task. ONE row is returned at most; a
// concurrent dispatcher receives none.
func (s *Store) ClaimPluginAction(ctx context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (PluginActionTaskRow, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.claimPluginAction(ctx, tenantID, owner, lease)
	}
	row, err := scanPluginAction(s.pool.QueryRow(ctx,
		`WITH candidate AS (
		     SELECT id FROM plugin_action_tasks
		      WHERE tenant_id=$1 AND state='pending'
		      ORDER BY created_at, id
		      LIMIT 1
		      FOR UPDATE SKIP LOCKED
		 )
		 UPDATE plugin_action_tasks t
		    SET state='running',
		        attempts=t.attempts+1,
		        lease_owner=$2,
		        lease_expires_at=now()+$3::interval,
		        updated_at=now()
		   FROM candidate
		  WHERE t.id=candidate.id
		 RETURNING `+pluginActionColumnsQualified, tenantID, owner, lease.String()))
	if errors.Is(err, ErrNotFound) {
		return PluginActionTaskRow{}, false, nil
	}
	if err != nil {
		return PluginActionTaskRow{}, false, fmt.Errorf("store: claim plugin action: %w", err)
	}
	return row, true, nil
}

// RenewPluginAction extends a live lease. false means the lease is no longer
// owned (expired or taken over).
func (s *Store) RenewPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error) {
	if s.sqlite != nil {
		return s.sqlite.renewPluginAction(ctx, tenantID, taskID, owner, lease)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE plugin_action_tasks
		    SET lease_expires_at=now()+$4::interval, updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3
		    AND lease_expires_at IS NOT NULL AND lease_expires_at > now()`,
		tenantID, taskID, owner, lease.String())
	if err != nil {
		return false, fmt.Errorf("store: renew plugin action: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// SettlePluginAction moves running→succeeded/failed for the current owner.
func (s *Store) SettlePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner, state string, result json.RawMessage, code, message string) (bool, error) {
	if s.sqlite != nil {
		return s.sqlite.settlePluginAction(ctx, tenantID, taskID, owner, state, result, code, message)
	}
	if state != PluginActionSucceeded && state != PluginActionFailed {
		return false, fmt.Errorf("%w: settle state %q", ErrPluginActionWrongState, state)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE plugin_action_tasks
		    SET state=$4, result=$5, error_code=$6, error_message=$7,
		        lease_owner=NULL, lease_expires_at=NULL, settled_at=now(), updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3
		    AND lease_expires_at IS NOT NULL AND lease_expires_at > now()`,
		tenantID, taskID, owner, state, jsonOrNil(result), code, message)
	if err != nil {
		return false, fmt.Errorf("store: settle plugin action: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// MarkPluginActionUnknown moves running→unknown for the current owner.
func (s *Store) MarkPluginActionUnknown(ctx context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error) {
	if s.sqlite != nil {
		return s.sqlite.markPluginActionUnknown(ctx, tenantID, taskID, owner, reason)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE plugin_action_tasks
		    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
		        lease_owner=NULL, lease_expires_at=NULL,
		        error_code='outcome_unknown', error_message=$4, updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3`,
		tenantID, taskID, owner, messageOrReason(reason))
	if err != nil {
		return false, fmt.Errorf("store: mark plugin action unknown: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RetryPluginAction consumes the lease: attempts below the budget return the
// task to pending, otherwise it fails with attempts_exhausted.
func (s *Store) RetryPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.retryPluginAction(ctx, tenantID, taskID, owner, maxAttempts)
	}
	return s.transitionPluginAction(ctx,
		`UPDATE plugin_action_tasks
		    SET state = CASE WHEN attempts < $4 THEN 'pending' ELSE 'failed' END,
		        lease_owner=NULL,
		        lease_expires_at=NULL,
		        error_code = CASE WHEN attempts < $4 THEN '' ELSE 'attempts_exhausted' END,
		        error_message = CASE WHEN attempts < $4 THEN ''
		                             ELSE 'the task exceeded its retry budget without a stored outcome' END,
		        settled_at = CASE WHEN attempts < $4 THEN NULL ELSE now() END,
		        updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3
		  RETURNING `+pluginActionColumns,
		ErrPluginActionNotOwned, tenantID, taskID, owner, maxAttempts)
}

// RequeueUnknownPluginAction settles an unknown task the plugin has no record
// of. A retry-safe task under the budget returns to pending; otherwise it
// fails with attempts_exhausted or outcome_unknown.
func (s *Store) RequeueUnknownPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.requeueUnknownPluginAction(ctx, tenantID, taskID, maxAttempts)
	}
	return s.transitionPluginAction(ctx,
		`UPDATE plugin_action_tasks
		    SET state = CASE WHEN retry_safe AND attempts < $3 THEN 'pending' ELSE 'failed' END,
		        lease_owner=NULL,
		        lease_expires_at=NULL,
		        error_code = CASE WHEN retry_safe AND attempts < $3 THEN ''
		                          WHEN retry_safe THEN 'attempts_exhausted'
		                          ELSE 'outcome_unknown' END,
		        error_message = CASE WHEN retry_safe AND attempts < $3 THEN ''
		                             WHEN retry_safe THEN 'the task exceeded its retry budget without a stored outcome'
		                             ELSE 'the plugin has no record of this action and it is not retry-safe' END,
		        settled_at = CASE WHEN retry_safe AND attempts < $3 THEN NULL ELSE now() END,
		        updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='unknown'
		  RETURNING `+pluginActionColumns,
		ErrPluginActionWrongState, tenantID, taskID, maxAttempts)
}

// ResolvePluginAction settles an unknown task from the plugin's stored result.
func (s *Store) ResolvePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, state string, result json.RawMessage, code, message string) (PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.resolvePluginAction(ctx, tenantID, taskID, state, result, code, message)
	}
	if state != PluginActionSucceeded && state != PluginActionFailed {
		return PluginActionTaskRow{}, fmt.Errorf("%w: resolve state %q", ErrPluginActionWrongState, state)
	}
	return s.transitionPluginAction(ctx,
		`UPDATE plugin_action_tasks
		    SET state=$3, result=$4, error_code=$5, error_message=$6,
		        lease_owner=NULL, lease_expires_at=NULL, settled_at=now(), updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state='unknown'
		  RETURNING `+pluginActionColumns,
		ErrPluginActionWrongState, tenantID, taskID, state, jsonOrNil(result), code, message)
}

// FailPluginAction moves any non-terminal task to failed.
func (s *Store) FailPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, code, message string) (PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.failPluginAction(ctx, tenantID, taskID, code, message)
	}
	return s.transitionPluginAction(ctx,
		`UPDATE plugin_action_tasks
		    SET state='failed', error_code=$3, error_message=$4,
		        lease_owner=NULL, lease_expires_at=NULL, settled_at=now(), updated_at=now()
		  WHERE tenant_id=$1 AND id=$2 AND state NOT IN ('succeeded', 'failed')
		  RETURNING `+pluginActionColumns,
		ErrPluginActionWrongState, tenantID, taskID, code, message)
}

func (s *Store) transitionPluginAction(ctx context.Context, query string, notAffected error, args ...any) (PluginActionTaskRow, error) {
	row, err := scanPluginAction(s.pool.QueryRow(ctx, query, args...))
	if errors.Is(err, ErrNotFound) {
		return PluginActionTaskRow{}, notAffected
	}
	if err != nil {
		return PluginActionTaskRow{}, fmt.Errorf("store: transition plugin action: %w", err)
	}
	return row, nil
}

// ExpirePluginActionLeases moves every expired running task to unknown. The
// previous owner is retained for audit; a task never returns directly to
// pending from an expired lease.
func (s *Store) ExpirePluginActionLeases(ctx context.Context, tenantID uuid.UUID, now time.Time) ([]PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.expirePluginActionLeases(ctx, tenantID, now)
	}
	rows, err := s.pool.Query(ctx,
		`UPDATE plugin_action_tasks
		    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
		        lease_owner=NULL, lease_expires_at=NULL,
		        error_code='lease_expired',
		        error_message='the dispatcher lease expired before the task settled',
		        updated_at=now()
		  WHERE tenant_id=$1 AND state='running'
		    AND lease_expires_at IS NOT NULL AND lease_expires_at < $2
		  RETURNING `+pluginActionColumns, tenantID, now)
	if err != nil {
		return nil, fmt.Errorf("store: expire plugin action leases: %w", err)
	}
	defer rows.Close()
	var out []PluginActionTaskRow
	for rows.Next() {
		row, err := scanPluginAction(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan expired plugin action: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// RecoverRunningPluginActions marks every running task unknown at startup.
// A kernel restart proves the previous dispatcher is gone, so a lease that is
// still inside its expiry window is not a live owner: waiting for it would
// strand the task for the full lease duration. The previous owner is retained
// for audit; the plugin's durable idempotency record settles the task.
func (s *Store) RecoverRunningPluginActions(ctx context.Context, tenantID uuid.UUID, reason string) ([]PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.recoverRunningPluginActions(ctx, tenantID, reason)
	}
	rows, err := s.pool.Query(ctx,
		`UPDATE plugin_action_tasks
		    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
		        lease_owner=NULL, lease_expires_at=NULL,
		        error_code='kernel_restart', error_message=$2, updated_at=now()
		  WHERE tenant_id=$1 AND state='running'
		  RETURNING `+pluginActionColumns, tenantID, messageOrReason(reason))
	if err != nil {
		return nil, fmt.Errorf("store: recover running plugin actions: %w", err)
	}
	defer rows.Close()
	return collectPluginActions(rows)
}

// ListPluginActionsByState returns one state's tasks, oldest first.
func (s *Store) ListPluginActionsByState(ctx context.Context, tenantID uuid.UUID, state string, limit int) ([]PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listPluginActionsByState(ctx, tenantID, state, limit)
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+pluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1 AND state=$2
		 ORDER BY created_at, id LIMIT $3`, tenantID, state, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer rows.Close()
	return collectPluginActions(rows)
}

// ListPluginActions returns the tenant's newest tasks.
func (s *Store) ListPluginActions(ctx context.Context, tenantID uuid.UUID, limit int) ([]PluginActionTaskRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listPluginActions(ctx, tenantID, limit)
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+pluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1
		 ORDER BY created_at DESC, id LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer rows.Close()
	return collectPluginActions(rows)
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
