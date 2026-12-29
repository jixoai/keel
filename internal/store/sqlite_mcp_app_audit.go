// MCP app audit on SQLite (control schema v5).
//
// PostgreSQL keeps mcp_app_audit in the main schema, scoped per tenant by RLS
// with nullable tenant_id for process-global catalogue rows. SQLite's control
// file is the catalog half of the multi-file layout, so the table lives there
// (control schema v5): every row carries tenant_id, a lifecycle write never
// opens a tenant file, and a boot read does not initialize one. Rows are read
// with the explicit tenant predicate (tenant_id IS NULL OR tenant_id = ?), so
// NULL-tenant rows stay visible to every tenant exactly like the PostgreSQL
// product reader; a nil tenant argument reads the deployment-wide trail.
//
// ts is INTEGER Unix microseconds, UUIDs are TEXT, detail is bounded by the
// shared store method (sanitizeAuditText) before this file persists the row.

package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) appendMCPAppAudit(ctx context.Context, entry MCPAppAuditEntry) (MCPAppAuditEntry, error) {
	var auditID int64
	err := b.withControlWriteTx(ctx, func(tx storage.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(MAX(audit_id), 0) + 1 FROM mcp_app_audit`).Scan(&auditID); err != nil {
			return fmt.Errorf("store: allocate mcp app audit id: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO mcp_app_audit (audit_id, ts, tenant_id, session_id, server, app_id, action, result, detail)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)`,
			auditID, entry.TS.UTC().UnixMicro(), nullableUUIDText(entry.TenantID),
			nullableUUIDText(entry.SessionID), entry.Server, entry.AppID, entry.Action,
			entry.Result, entry.Detail); err != nil {
			return fmt.Errorf("store: append mcp app audit: %w", err)
		}
		return nil
	})
	if err != nil {
		return MCPAppAuditEntry{}, err
	}
	entry.AuditID = auditID
	return entry, nil
}

func (b *sqliteBackend) listMCPAppAudit(ctx context.Context, tenantID *uuid.UUID, appID, action string, after int64, limit int) ([]MCPAppAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT audit_id, ts, tenant_id, session_id, server, app_id, action, result, detail
		FROM mcp_app_audit
		WHERE audit_id > ?1`
	args := []any{after}
	if tenantID != nil {
		query += ` AND (tenant_id IS NULL OR tenant_id = ?2)`
		args = append(args, tenantID.String())
	}
	if appID != "" {
		args = append(args, sanitizeAuditText(appID, 128))
		query += fmt.Sprintf(" AND app_id = ?%d", len(args))
	}
	if action != "" {
		args = append(args, sanitizeAuditText(action, 64))
		query += fmt.Sprintf(" AND action = ?%d", len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY audit_id LIMIT ?%d", len(args))
	rows, err := b.control.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list mcp app audit: %w", err)
	}
	defer rows.Close()
	out := make([]MCPAppAuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry           MCPAppAuditEntry
			ts              int64
			tenant, session sql.NullString
		)
		if err := rows.Scan(&entry.AuditID, &ts, &tenant, &session, &entry.Server,
			&entry.AppID, &entry.Action, &entry.Result, &entry.Detail); err != nil {
			return nil, fmt.Errorf("store: scan mcp app audit: %w", err)
		}
		entry.TS = microTime(ts)
		if tenant.Valid && tenant.String != "" {
			parsed, err := uuid.Parse(tenant.String)
			if err != nil {
				return nil, fmt.Errorf("store: scan mcp app audit tenant %q: %w", tenant.String, err)
			}
			entry.TenantID = &parsed
		}
		if session.Valid && session.String != "" {
			parsed, err := uuid.Parse(session.String)
			if err != nil {
				return nil, fmt.Errorf("store: scan mcp app audit session %q: %w", session.String, err)
			}
			entry.SessionID = &parsed
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: scan mcp app audit: %w", err)
	}
	return out, nil
}
