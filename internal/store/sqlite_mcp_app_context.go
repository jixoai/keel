//go:build sqlite

// MCP app model contexts on SQLite (tenant schema v13).
//
// One overwrite-only row per (tenant, session, app): ui/update-model-context
// replaces the previous value and the next attempt reads it back. The row is
// tenant-local, so it lives in the tenant file and every statement carries
// tenant_id. UUIDs are TEXT, the two documents are TEXT JSON, updated_at is
// INTEGER Unix microseconds. The shared store method owns document validation
// and bounds; this file only persists the normalized row.

package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) upsertMCPAppContext(ctx context.Context, entry MCPAppContext) error {
	var content, structured any
	if len(entry.Content) > 0 {
		content = string(entry.Content)
	}
	if len(entry.Structured) > 0 {
		structured = string(entry.Structured)
	}
	updatedAt := entry.UpdatedAt.UTC().UnixMicro()
	return b.withTenantWriteTx(ctx, entry.TenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO mcp_app_contexts (tenant_id, session_id, app_id, content, structured, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (tenant_id, session_id, app_id) DO UPDATE
			 SET content = excluded.content,
			     structured = excluded.structured,
			     updated_at = excluded.updated_at`,
			entry.TenantID.String(), entry.SessionID.String(), entry.AppID,
			content, structured, updatedAt); err != nil {
			return fmt.Errorf("store: upsert mcp app context: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) listMCPAppContexts(ctx context.Context, tenantID, sessionID uuid.UUID) ([]MCPAppContext, error) {
	out := make([]MCPAppContext, 0, 4)
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		rows, err := db.Query(ctx,
			`SELECT app_id, content, structured, updated_at FROM mcp_app_contexts
			 WHERE tenant_id = $1 AND session_id = $2
			 ORDER BY updated_at, app_id`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return fmt.Errorf("store: list mcp app contexts: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				entry               MCPAppContext
				content, structured sql.NullString
				updatedAt           int64
			)
			if err := rows.Scan(&entry.AppID, &content, &structured, &updatedAt); err != nil {
				return fmt.Errorf("store: scan mcp app context: %w", err)
			}
			entry.TenantID = tenantID
			entry.SessionID = sessionID
			if content.Valid {
				entry.Content = []byte(content.String)
			}
			if structured.Valid {
				entry.Structured = []byte(structured.String)
			}
			entry.UpdatedAt = microTime(updatedAt)
			out = append(out, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
