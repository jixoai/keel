//go:build sqlite

package store

// Durable plugin action tasks on SQLite (tenant schema v15).
//
// Every row lives in the owning tenant's file, so a task is never visible to
// another tenant. The single-winner claim is one BEGIN IMMEDIATE transaction
// on that file: the database's write lock serializes claims across processes,
// and the in-process per-file writer slot serializes them inside this process.
// The SQL statements mirror PostgreSQL's plugin_actions.go one-for-one.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

const sqlitePluginActionColumns = `id, tenant_id, plugin_id, method, capability, idempotency_key,
	payload, payload_sha256, retry_safe, state, attempts, COALESCE(lease_owner, ''),
	lease_expires_at, result, error_code, error_message, previous_owner, created_at, updated_at,
	settled_at`

type pluginActionScanner interface {
	Scan(dest ...any) error
}

func scanSQLitePluginAction(row pluginActionScanner) (PluginActionTaskRow, error) {
	var (
		out                     PluginActionTaskRow
		rawID, rawTenant        string
		payload, result         sql.NullString
		retrySafe               int64
		attempts                int64
		leaseExpires, settledAt sql.NullInt64
		createdAt, updatedAt    int64
	)
	if err := row.Scan(&rawID, &rawTenant, &out.PluginID, &out.Method, &out.Capability,
		&out.IdempotencyKey, &payload, &out.PayloadSHA256, &retrySafe, &out.State,
		&attempts, &out.LeaseOwner, &leaseExpires, &result, &out.ErrorCode, &out.ErrorMessage,
		&out.PreviousOwner, &createdAt, &updatedAt, &settledAt); err != nil {
		return PluginActionTaskRow{}, err
	}
	var err error
	if out.ID, err = uuid.Parse(rawID); err != nil {
		return PluginActionTaskRow{}, err
	}
	if out.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return PluginActionTaskRow{}, err
	}
	if payload.Valid {
		out.Payload = json.RawMessage(payload.String)
	}
	if result.Valid {
		out.Result = json.RawMessage(result.String)
	}
	out.RetrySafe = retrySafe != 0
	out.Attempts = int(attempts)
	if leaseExpires.Valid {
		value := microTime(leaseExpires.Int64)
		out.LeaseExpiresAt = &value
	}
	if settledAt.Valid {
		value := microTime(settledAt.Int64)
		out.SettledAt = &value
	}
	out.CreatedAt = microTime(createdAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

func getPluginActionQuery(ctx context.Context, q storage.RowQueryer, tenantID, taskID uuid.UUID) (PluginActionTaskRow, error) {
	row, err := scanSQLitePluginAction(q.QueryRow(ctx,
		`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1 AND id=$2`, tenantID.String(), taskID.String()))
	if errors.Is(err, ErrNotFound) {
		return PluginActionTaskRow{}, ErrPluginActionNotFound
	}
	if err != nil {
		return PluginActionTaskRow{}, err
	}
	return row, nil
}

func pluginActionLeaseMicros(lease time.Duration) int64 {
	micros := lease.Microseconds()
	if micros < 1 {
		return 1
	}
	return micros
}

func (b *sqliteBackend) enqueuePluginAction(ctx context.Context, task PluginActionTaskRow) (PluginActionTaskRow, bool, error) {
	if len(task.Payload) == 0 {
		task.Payload = json.RawMessage(`{}`)
	}
	if task.State == "" {
		// Parity with PostgreSQL: enqueue is always born pending; the caller's
		// zero state must not turn into a CHECK violation.
		task.State = PluginActionPending
	}
	now := microsNow()
	var (
		stored  PluginActionTaskRow
		created bool
	)
	err := b.withTenantWrite(ctx, task.TenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO plugin_action_tasks
			 (id, tenant_id, plugin_id, method, capability, idempotency_key, payload, payload_sha256,
			  retry_safe, state, attempts, created_at, updated_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,0,$11,$11)
			 ON CONFLICT (tenant_id, plugin_id, method, idempotency_key) DO NOTHING`,
			task.ID.String(), task.TenantID.String(), task.PluginID, task.Method, task.Capability,
			task.IdempotencyKey, string(task.Payload), task.PayloadSHA256, sqliteBool(task.RetrySafe),
			task.State, now)
		if err != nil {
			return fmt.Errorf("store: enqueue plugin action: %w", err)
		}
		created = tag.RowsAffected() == 1
		if created {
			stored, err = getPluginActionQuery(ctx, tx, task.TenantID, task.ID)
			return err
		}
		stored, err = scanSQLitePluginAction(tx.QueryRow(ctx,
			`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
			 WHERE tenant_id=$1 AND plugin_id=$2 AND method=$3 AND idempotency_key=$4`,
			task.TenantID.String(), task.PluginID, task.Method, task.IdempotencyKey))
		if errors.Is(err, ErrNotFound) {
			return ErrPluginActionNotFound
		}
		if err != nil {
			return fmt.Errorf("store: read plugin action by key: %w", err)
		}
		if stored.PayloadSHA256 != task.PayloadSHA256 {
			return fmt.Errorf("%w: key %q", ErrPluginActionConflict, task.IdempotencyKey)
		}
		return nil
	})
	if err != nil {
		return PluginActionTaskRow{}, false, err
	}
	return stored, created, nil
}

func (b *sqliteBackend) getPluginAction(ctx context.Context, tenantID, taskID uuid.UUID) (PluginActionTaskRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return PluginActionTaskRow{}, fmt.Errorf("store: get plugin action: %w", err)
	}
	defer release()
	return getPluginActionQuery(ctx, db, tenantID, taskID)
}

func (b *sqliteBackend) claimPluginAction(ctx context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (PluginActionTaskRow, bool, error) {
	now := microsNow()
	expires := now + pluginActionLeaseMicros(lease)
	var (
		out   PluginActionTaskRow
		found bool
	)
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		var id string
		err := tx.QueryRow(ctx,
			`SELECT id FROM plugin_action_tasks
			 WHERE tenant_id=$1 AND state='pending'
			 ORDER BY created_at, id LIMIT 1`, tenantID.String()).Scan(&id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: select plugin action candidate: %w", err)
		}
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state='running', attempts=attempts+1, lease_owner=$3,
			        lease_expires_at=$4, updated_at=$5
			  WHERE tenant_id=$1 AND id=$2 AND state='pending'`,
			tenantID.String(), id, owner, expires, now)
		if err != nil {
			return fmt.Errorf("store: claim plugin action: %w", err)
		}
		if tag.RowsAffected() != 1 {
			// Another writer won between the select and the update; this can
			// only happen if the file's write lock did not serialize, which
			// BEGIN IMMEDIATE prevents. Return no task rather than a second
			// owner.
			return nil
		}
		taskID, err := uuid.Parse(id)
		if err != nil {
			return err
		}
		out, err = getPluginActionQuery(ctx, tx, tenantID, taskID)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return PluginActionTaskRow{}, false, err
	}
	return out, found, nil
}

func (b *sqliteBackend) renewPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error) {
	now := microsNow()
	expires := now + pluginActionLeaseMicros(lease)
	var renewed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET lease_expires_at=$4, updated_at=$5
			  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3
			    AND lease_expires_at IS NOT NULL AND lease_expires_at > $5`,
			tenantID.String(), taskID.String(), owner, expires, now)
		if err != nil {
			return fmt.Errorf("store: renew plugin action: %w", err)
		}
		renewed = tag.RowsAffected() == 1
		return nil
	})
	return renewed, err
}

func (b *sqliteBackend) settlePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner, state string, result json.RawMessage, code, message string) (bool, error) {
	if state != PluginActionSucceeded && state != PluginActionFailed {
		return false, fmt.Errorf("%w: settle state %q", ErrPluginActionWrongState, state)
	}
	now := microsNow()
	var settled bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state=$4, result=$5, error_code=$6, error_message=$7,
			        lease_owner=NULL, lease_expires_at=NULL, settled_at=$8, updated_at=$8
			  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3
			    AND lease_expires_at IS NOT NULL AND lease_expires_at > $8`,
			tenantID.String(), taskID.String(), owner, state, sqliteJSON(result), code, message, now)
		if err != nil {
			return fmt.Errorf("store: settle plugin action: %w", err)
		}
		settled = tag.RowsAffected() == 1
		return nil
	})
	return settled, err
}

func (b *sqliteBackend) markPluginActionUnknown(ctx context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error) {
	now := microsNow()
	var changed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
			        lease_owner=NULL, lease_expires_at=NULL,
			        error_code='outcome_unknown', error_message=$4, updated_at=$5
			  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3`,
			tenantID.String(), taskID.String(), owner, messageOrReason(reason), now)
		if err != nil {
			return fmt.Errorf("store: mark plugin action unknown: %w", err)
		}
		changed = tag.RowsAffected() == 1
		return nil
	})
	return changed, err
}

func (b *sqliteBackend) retryPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (PluginActionTaskRow, error) {
	now := microsNow()
	var out PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state = CASE WHEN attempts < $4 THEN 'pending' ELSE 'failed' END,
			        lease_owner=NULL,
			        lease_expires_at=NULL,
			        error_code = CASE WHEN attempts < $4 THEN '' ELSE 'attempts_exhausted' END,
			        error_message = CASE WHEN attempts < $4 THEN ''
			                             ELSE 'the task exceeded its retry budget without a stored outcome' END,
			        settled_at = CASE WHEN attempts < $4 THEN NULL ELSE $5 END,
			        updated_at=$5
			  WHERE tenant_id=$1 AND id=$2 AND state='running' AND lease_owner=$3`,
			tenantID.String(), taskID.String(), owner, maxAttempts, now)
		if err != nil {
			return fmt.Errorf("store: retry plugin action: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return ErrPluginActionNotOwned
		}
		out, err = getPluginActionQuery(ctx, tx, tenantID, taskID)
		return err
	})
	if err != nil {
		return PluginActionTaskRow{}, err
	}
	return out, nil
}

func (b *sqliteBackend) requeueUnknownPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (PluginActionTaskRow, error) {
	now := microsNow()
	var out PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state = CASE WHEN retry_safe = 1 AND attempts < $3 THEN 'pending' ELSE 'failed' END,
			        lease_owner=NULL,
			        lease_expires_at=NULL,
			        error_code = CASE WHEN retry_safe = 1 AND attempts < $3 THEN ''
			                          WHEN retry_safe = 1 THEN 'attempts_exhausted'
			                          ELSE 'outcome_unknown' END,
			        error_message = CASE WHEN retry_safe = 1 AND attempts < $3 THEN ''
			                             WHEN retry_safe = 1 THEN 'the task exceeded its retry budget without a stored outcome'
			                             ELSE 'the plugin has no record of this action and it is not retry-safe' END,
			        settled_at = CASE WHEN retry_safe = 1 AND attempts < $3 THEN NULL ELSE $4 END,
			        updated_at=$4
			  WHERE tenant_id=$1 AND id=$2 AND state='unknown'`,
			tenantID.String(), taskID.String(), maxAttempts, now)
		if err != nil {
			return fmt.Errorf("store: requeue unknown plugin action: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return ErrPluginActionWrongState
		}
		out, err = getPluginActionQuery(ctx, tx, tenantID, taskID)
		return err
	})
	if err != nil {
		return PluginActionTaskRow{}, err
	}
	return out, nil
}

func (b *sqliteBackend) resolvePluginAction(ctx context.Context, tenantID, taskID uuid.UUID, state string, result json.RawMessage, code, message string) (PluginActionTaskRow, error) {
	if state != PluginActionSucceeded && state != PluginActionFailed {
		return PluginActionTaskRow{}, fmt.Errorf("%w: resolve state %q", ErrPluginActionWrongState, state)
	}
	now := microsNow()
	var out PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state=$3, result=$4, error_code=$5, error_message=$6,
			        lease_owner=NULL, lease_expires_at=NULL, settled_at=$7, updated_at=$7
			  WHERE tenant_id=$1 AND id=$2 AND state='unknown'`,
			tenantID.String(), taskID.String(), state, sqliteJSON(result), code, message, now)
		if err != nil {
			return fmt.Errorf("store: resolve plugin action: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return ErrPluginActionWrongState
		}
		out, err = getPluginActionQuery(ctx, tx, tenantID, taskID)
		return err
	})
	if err != nil {
		return PluginActionTaskRow{}, err
	}
	return out, nil
}

func (b *sqliteBackend) failPluginAction(ctx context.Context, tenantID, taskID uuid.UUID, code, message string) (PluginActionTaskRow, error) {
	now := microsNow()
	var out PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state='failed', error_code=$3, error_message=$4,
			        lease_owner=NULL, lease_expires_at=NULL, settled_at=$5, updated_at=$5
			  WHERE tenant_id=$1 AND id=$2 AND state NOT IN ('succeeded', 'failed')`,
			tenantID.String(), taskID.String(), code, message, now)
		if err != nil {
			return fmt.Errorf("store: fail plugin action: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return ErrPluginActionWrongState
		}
		out, err = getPluginActionQuery(ctx, tx, tenantID, taskID)
		return err
	})
	if err != nil {
		return PluginActionTaskRow{}, err
	}
	return out, nil
}

func (b *sqliteBackend) expirePluginActionLeases(ctx context.Context, tenantID uuid.UUID, now time.Time) ([]PluginActionTaskRow, error) {
	micros := now.UnixMicro()
	var out []PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
			        lease_owner=NULL, lease_expires_at=NULL,
			        error_code='lease_expired',
			        error_message='the dispatcher lease expired before the task settled',
			        updated_at=$3
			  WHERE tenant_id=$1 AND state='running'
			    AND lease_expires_at IS NOT NULL AND lease_expires_at < $2`,
			tenantID.String(), micros, micros); err != nil {
			return fmt.Errorf("store: expire plugin action leases: %w", err)
		}
		rows, err := tx.Query(ctx,
			`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
			 WHERE tenant_id=$1 AND state='unknown' AND error_code='lease_expired' AND updated_at=$2
			 ORDER BY created_at, id`, tenantID.String(), micros)
		if err != nil {
			return fmt.Errorf("store: list expired plugin actions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			row, err := scanSQLitePluginAction(rows)
			if err != nil {
				return fmt.Errorf("store: scan expired plugin action: %w", err)
			}
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) recoverRunningPluginActions(ctx context.Context, tenantID uuid.UUID, reason string) ([]PluginActionTaskRow, error) {
	now := microsNow()
	var out []PluginActionTaskRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE plugin_action_tasks
			    SET state='unknown', previous_owner=COALESCE(lease_owner, ''),
			        lease_owner=NULL, lease_expires_at=NULL,
			        error_code='kernel_restart', error_message=$2, updated_at=$3
			  WHERE tenant_id=$1 AND state='running'`,
			tenantID.String(), messageOrReason(reason), now); err != nil {
			return fmt.Errorf("store: recover running plugin actions: %w", err)
		}
		rows, err := tx.Query(ctx,
			`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
			 WHERE tenant_id=$1 AND state='unknown' AND error_code='kernel_restart' AND updated_at=$2
			 ORDER BY created_at, id`, tenantID.String(), now)
		if err != nil {
			return fmt.Errorf("store: list recovered plugin actions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			row, err := scanSQLitePluginAction(rows)
			if err != nil {
				return fmt.Errorf("store: scan recovered plugin action: %w", err)
			}
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) listPluginActionsByState(ctx context.Context, tenantID uuid.UUID, state string, limit int) ([]PluginActionTaskRow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1 AND state=$2
		 ORDER BY created_at, id LIMIT $3`, tenantID.String(), state, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer rows.Close()
	return collectSQLitePluginActions(rows)
}

func (b *sqliteBackend) listPluginActions(ctx context.Context, tenantID uuid.UUID, limit int) ([]PluginActionTaskRow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT `+sqlitePluginActionColumns+` FROM plugin_action_tasks
		 WHERE tenant_id=$1
		 ORDER BY created_at DESC, id LIMIT $2`, tenantID.String(), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin actions: %w", err)
	}
	defer rows.Close()
	return collectSQLitePluginActions(rows)
}

func collectSQLitePluginActions(rows storage.Rows) ([]PluginActionTaskRow, error) {
	var out []PluginActionTaskRow
	for rows.Next() {
		row, err := scanSQLitePluginAction(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan plugin action: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func sqliteJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
