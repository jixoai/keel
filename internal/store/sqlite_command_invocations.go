//go:build sqlite

// Command invocation state machine on the tenant file (tenant schema v17).
//
// One chat command call is one row keyed by (tenant, session, requestId); the
// row is the durable idempotency/audit truth and the event log carries only the
// user-facing `command.invoked` projection. The statements mirror PostgreSQL's
// command_invocations.go one-for-one, translated to the tenant-file conventions
// (TEXT uuid/JSON, INTEGER Unix microseconds).
//
// Lease semantics are deliberately process-local: the row's lease_until is a
// deadline the live executor renews, and a replay that finds it expired may
// reclaim. SQLite has no cross-process lease primitive (the adapter reports
// CrossProcessLeases=false), so the supported profile is one process; the
// claim's single-winner guarantee comes from BEGIN IMMEDIATE plus the
// conditional UPDATE, exactly like the durable plugin-action task claim.
package store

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

const sqliteCommandInvocationColumns = `tenant_id, session_id, request_id, command, source, actor,
	status, COALESCE(decision_id, ''), args_hash, args_bytes, duration_ms, event_seq,
	result, truncated, error_code, error_message, lease_until, created_at, updated_at`

func scanSQLiteCommandInvocation(row storage.Row) (CommandInvocation, error) {
	var (
		out                        CommandInvocation
		rawTenant, rawSession      string
		decisionID                 string
		result                     sql.NullString
		truncated                  int64
		leaseUntil                 sql.NullInt64
		createdAtMicros, updMicros int64
	)
	if err := row.Scan(
		&rawTenant, &rawSession, &out.RequestID, &out.Command, &out.Source, &out.Actor,
		&out.Status, &decisionID, &out.ArgsHash, &out.ArgsBytes,
		&out.DurationMs, &out.EventSeq, &result, &truncated,
		&out.ErrorCode, &out.ErrorMessage, &leaseUntil, &createdAtMicros, &updMicros,
	); err != nil {
		return CommandInvocation{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return CommandInvocation{}, fmt.Errorf("store: scan command invocation: %w", err)
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return CommandInvocation{}, fmt.Errorf("store: scan command invocation: %w", err)
	}
	out.TenantID = tenantID
	out.SessionID = sessionID
	out.DecisionID = decisionID
	if result.Valid && result.String != "" {
		out.Result = json.RawMessage(result.String)
	}
	out.Truncated = truncated != 0
	if leaseUntil.Valid {
		value := microTime(leaseUntil.Int64)
		out.LeaseUntil = &value
	}
	out.CreatedAt = microTime(createdAtMicros)
	out.UpdatedAt = microTime(updMicros)
	return out, nil
}

// sqliteGetCommandInvocation reads one row inside the caller's transaction.
func sqliteGetCommandInvocation(ctx context.Context, q storage.RowQueryer, tenantID, sessionID uuid.UUID, requestID string) (CommandInvocation, bool, error) {
	row, err := scanSQLiteCommandInvocation(q.QueryRow(ctx,
		`SELECT `+sqliteCommandInvocationColumns+`
		   FROM command_invocations
		  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID.String(), sessionID.String(), requestID))
	if errors.Is(err, ErrNotFound) {
		return CommandInvocation{}, false, nil
	}
	if err != nil {
		return CommandInvocation{}, false, fmt.Errorf("store: get command invocation: %w", err)
	}
	return row, true, nil
}

// claimCommandInvocation inserts the running row, reclaims an expired running
// lease, or returns the existing row. The whole decision runs in one BEGIN
// IMMEDIATE transaction, so the read-then-update sequence is serialized by the
// tenant file's writer lock.
func (b *sqliteBackend) claimCommandInvocation(ctx context.Context, row CommandInvocation, lease time.Duration) (CommandInvocation, bool, error) {
	if row.TenantID == uuid.Nil || row.SessionID == uuid.Nil || row.RequestID == "" {
		return CommandInvocation{}, false, errors.New("store: command invocation needs tenant, session and requestId")
	}
	if row.Status == "" {
		row.Status = CommandStatusRunning
	}
	now := microsNow()
	leaseUntil := now + leaseMicros(lease)
	var (
		out   CommandInvocation
		owned bool
	)
	err := b.withTenantWrite(ctx, row.TenantID, func(tx *sqliteadapter.Tx) error {
		inserted, err := sqliteClaimInsert(ctx, tx, row, now, leaseUntil)
		if err != nil {
			return err
		}
		if inserted {
			out, err = scanSQLiteCommandInvocation(tx.QueryRow(ctx,
				`SELECT `+sqliteCommandInvocationColumns+`
				   FROM command_invocations
				  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
				row.TenantID.String(), row.SessionID.String(), row.RequestID))
			if err != nil {
				return fmt.Errorf("store: read claimed command invocation: %w", err)
			}
			owned = true
			return nil
		}
		existing, found, err := sqliteGetCommandInvocation(ctx, tx, row.TenantID, row.SessionID, row.RequestID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("store: command invocation %q vanished after a conflict", row.RequestID)
		}
		if existing.Status != CommandStatusRunning {
			out = existing
			return nil
		}
		// An expired lease belongs to a crashed/abandoned executor. The
		// conditional UPDATE is the CAS: exactly one replay reclaims it.
		tag, err := tx.Exec(ctx,
			`UPDATE command_invocations
			    SET status = 'running', lease_until = $4, updated_at = $5
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3
			    AND status = 'running'
			    AND (lease_until IS NULL OR lease_until <= $5)`,
			row.TenantID.String(), row.SessionID.String(), row.RequestID, leaseUntil, now)
		if err != nil {
			return fmt.Errorf("store: reclaim command invocation: %w", err)
		}
		if tag.RowsAffected() == 1 {
			out, err = scanSQLiteCommandInvocation(tx.QueryRow(ctx,
				`SELECT `+sqliteCommandInvocationColumns+`
				   FROM command_invocations
				  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
				row.TenantID.String(), row.SessionID.String(), row.RequestID))
			if err != nil {
				return fmt.Errorf("store: read reclaimed command invocation: %w", err)
			}
			owned = true
			return nil
		}
		// A live lease: read the row again (the winner may have advanced it).
		out, found, err = sqliteGetCommandInvocation(ctx, tx, row.TenantID, row.SessionID, row.RequestID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("store: command invocation %q disappeared", row.RequestID)
		}
		return nil
	})
	if err != nil {
		return CommandInvocation{}, false, err
	}
	return out, owned, nil
}

// sqliteClaimInsert inserts the initial running row. A duplicate key is not an
// error: the caller then reads the existing row in the same transaction.
func sqliteClaimInsert(ctx context.Context, tx storage.Executor, row CommandInvocation, now, leaseUntil int64) (bool, error) {
	var decision any
	if row.DecisionID != "" {
		decision = row.DecisionID
	}
	var result any
	if len(row.Result) > 0 {
		result = string(row.Result)
	}
	tag, err := tx.Exec(ctx,
		`INSERT INTO command_invocations
		    (tenant_id, session_id, request_id, command, source, actor, status,
		     decision_id, args_hash, args_bytes, lease_until, result, truncated,
		     error_code, error_message, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16)
		 ON CONFLICT (tenant_id, session_id, request_id) DO NOTHING`,
		row.TenantID.String(), row.SessionID.String(), row.RequestID, row.Command,
		row.Source, row.Actor, row.Status, decision, row.ArgsHash, row.ArgsBytes,
		leaseUntil, result, int64(boolInt(row.Truncated)), row.ErrorCode, row.ErrorMessage, now)
	if err != nil {
		return false, fmt.Errorf("store: claim command invocation: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// claimCommandDecisionResult is the pending_decision -> running CAS: exactly
// one replay of an approved destructive command may execute.
func (b *sqliteBackend) claimCommandDecisionResult(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, lease time.Duration) (CommandInvocation, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil || requestID == "" {
		return CommandInvocation{}, false, errors.New("store: command invocation needs tenant, session and requestId")
	}
	now := microsNow()
	leaseUntil := now + leaseMicros(lease)
	var (
		out   CommandInvocation
		owned bool
	)
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE command_invocations
			    SET status = 'running', lease_until = $4, updated_at = $5
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3
			    AND status = 'pending_decision'`,
			tenantID.String(), sessionID.String(), requestID, leaseUntil, now)
		if err != nil {
			return fmt.Errorf("store: claim command decision result: %w", err)
		}
		current, found, err := sqliteGetCommandInvocation(ctx, tx, tenantID, sessionID, requestID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("store: command invocation %q not found", requestID)
		}
		owned = tag.RowsAffected() == 1
		out = current
		return nil
	})
	if err != nil {
		return CommandInvocation{}, false, err
	}
	return out, owned, nil
}

// renewCommandInvocation renews a live execution's lease. Only a running row is
// renewed, so a terminal row never regains a lease.
func (b *sqliteBackend) renewCommandInvocation(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, lease time.Duration) (bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil || requestID == "" {
		return false, errors.New("store: command invocation needs tenant, session and requestId")
	}
	now := microsNow()
	leaseUntil := now + leaseMicros(lease)
	var renewed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE command_invocations
			    SET lease_until = $4, updated_at = $5
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3
			    AND status = 'running'`,
			tenantID.String(), sessionID.String(), requestID, leaseUntil, now)
		if err != nil {
			return fmt.Errorf("store: renew command invocation: %w", err)
		}
		renewed = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return renewed, nil
}

// transitionCommandInvocation persists a state transition only from the status
// the caller observed. A running target keeps the live lease; every terminal
// target clears it, exactly like PostgreSQL's CASE.
func (b *sqliteBackend) transitionCommandInvocation(ctx context.Context, row CommandInvocation, from string) (bool, error) {
	if row.TenantID == uuid.Nil || row.SessionID == uuid.Nil || row.RequestID == "" {
		return false, errors.New("store: command invocation needs tenant, session and requestId")
	}
	var decision any
	if row.DecisionID != "" {
		decision = row.DecisionID
	}
	var result any
	if len(row.Result) > 0 {
		result = string(row.Result)
	}
	now := microsNow()
	var transitioned bool
	err := b.withTenantWrite(ctx, row.TenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE command_invocations
			    SET status = $5, decision_id = $6, duration_ms = $7, event_seq = $8,
			        result = $9, truncated = $10, error_code = $11, error_message = $12,
			        lease_until = CASE WHEN $5 = 'running' THEN lease_until ELSE NULL END,
			        updated_at = $13
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3 AND status = $4`,
			row.TenantID.String(), row.SessionID.String(), row.RequestID, from, row.Status,
			decision, row.DurationMs, row.EventSeq, result, int64(boolInt(row.Truncated)),
			row.ErrorCode, row.ErrorMessage, now)
		if err != nil {
			return fmt.Errorf("store: transition command invocation: %w", err)
		}
		transitioned = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return transitioned, nil
}

// getCommandInvocation reads one row outside a transaction (a WAL read, no
// writer lock). A foreign tenant/session answers found=false, never another row.
func (b *sqliteBackend) getCommandInvocation(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (CommandInvocation, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil || requestID == "" {
		return CommandInvocation{}, false, nil
	}
	var (
		out   CommandInvocation
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, found, err = sqliteGetCommandInvocation(ctx, q, tenantID, sessionID, requestID)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return CommandInvocation{}, false, nil
		}
		return CommandInvocation{}, false, err
	}
	return out, found, nil
}
