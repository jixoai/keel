//go:build sqlite

// Plugin inventory and lifecycle audit on SQLite (control schema v4).
//
// PostgreSQL keeps both tables in the catalog schema. The SQLite control file
// is the equivalent catalog: every row carries tenant_id, the inventory is
// keyed by (tenant_id, id), and the audit cursor is a monotonically increasing
// integer. They are control-level tables, so a lifecycle write never opens a
// tenant file and a boot read does not initialize one.
//
// The statements mirror plugin.go's PostgreSQL SQL one-for-one; UUIDs and JSON
// are TEXT and every timestamp is INTEGER Unix microseconds.

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) upsertPlugin(ctx context.Context, record PluginRecord) error {
	if record.TenantID == uuid.Nil {
		return errors.New("store: plugin tenant id is required")
	}
	if record.ID == "" {
		return errors.New("store: plugin id is required")
	}
	diagnostics, err := json.Marshal(record.Diagnostics)
	if err != nil {
		return fmt.Errorf("store: marshal plugin diagnostics: %w", err)
	}
	if record.Diagnostics == nil {
		diagnostics = []byte("[]")
	}
	source := record.Source
	if len(source) == 0 {
		source = json.RawMessage(`{}`)
	}
	manifest := record.Manifest
	if len(manifest) == 0 {
		manifest = json.RawMessage(`{}`)
	}
	installedAt := microsOrNow(record.InstalledAt)
	updatedAt := microsOrNow(record.UpdatedAt)
	if record.UpdatedAt.IsZero() {
		updatedAt = installedAt
	}
	return b.withControlWrite(ctx, func(db storage.DB) error {
		_, err := db.Exec(ctx,
			`INSERT INTO plugins (tenant_id, id, version, kind, state, bundled, source, manifest, content_hash, path, diagnostics,
			                      installed_at, updated_at, enabled_at, disabled_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
			 ON CONFLICT (tenant_id, id) DO UPDATE SET
			     version = EXCLUDED.version,
			     kind = EXCLUDED.kind,
			     state = EXCLUDED.state,
			     bundled = EXCLUDED.bundled,
			     source = EXCLUDED.source,
			     manifest = EXCLUDED.manifest,
			     content_hash = EXCLUDED.content_hash,
			     path = EXCLUDED.path,
			     diagnostics = EXCLUDED.diagnostics,
			     updated_at = EXCLUDED.updated_at,
			     enabled_at = EXCLUDED.enabled_at,
			     disabled_at = EXCLUDED.disabled_at`,
			record.TenantID.String(), record.ID, record.Version, record.Kind, record.State, boolInt(record.Bundled),
			string(source), string(manifest), record.ContentHash, record.Path, string(diagnostics),
			installedAt, updatedAt, nullableMicros(record.EnabledAt), nullableMicros(record.DisabledAt))
		if err != nil {
			return fmt.Errorf("store: upsert plugin: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) getPlugin(ctx context.Context, tenantID uuid.UUID, id string) (PluginRecord, bool, error) {
	if tenantID == uuid.Nil {
		return PluginRecord{}, false, errors.New("store: plugin tenant id is required")
	}
	row := b.control.QueryRow(ctx,
		`SELECT `+pluginColumns+` FROM plugins WHERE tenant_id = $1 AND id = $2`, tenantID.String(), id)
	record, err := scanPluginSQLite(row)
	if errors.Is(err, ErrNotFound) {
		return PluginRecord{}, false, nil
	}
	if err != nil {
		return PluginRecord{}, false, fmt.Errorf("store: get plugin: %w", err)
	}
	return record, true, nil
}

func (b *sqliteBackend) listPlugins(ctx context.Context, tenantID uuid.UUID) ([]PluginRecord, error) {
	if tenantID == uuid.Nil {
		return nil, errors.New("store: plugin tenant id is required")
	}
	rows, err := b.control.Query(ctx,
		`SELECT `+pluginColumns+` FROM plugins WHERE tenant_id = $1 ORDER BY id`, tenantID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list plugins: %w", err)
	}
	defer rows.Close()
	out := make([]PluginRecord, 0)
	for rows.Next() {
		record, err := scanPluginSQLite(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan plugin: %w", err)
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) deletePlugin(ctx context.Context, tenantID uuid.UUID, id string) (bool, error) {
	if tenantID == uuid.Nil {
		return false, errors.New("store: plugin tenant id is required")
	}
	var deleted bool
	err := b.withControlWrite(ctx, func(db storage.DB) error {
		result, err := db.Exec(ctx, `DELETE FROM plugins WHERE tenant_id = $1 AND id = $2`, tenantID.String(), id)
		if err != nil {
			return fmt.Errorf("store: delete plugin: %w", err)
		}
		deleted = result.RowsAffected() == 1
		return nil
	})
	return deleted, err
}

func (b *sqliteBackend) appendPluginAudit(ctx context.Context, entry PluginAuditEntry) (PluginAuditEntry, error) {
	if entry.TenantID == uuid.Nil {
		return PluginAuditEntry{}, errors.New("store: audit tenant id is required")
	}
	if entry.PluginID == "" {
		return PluginAuditEntry{}, errors.New("store: audit plugin id is required")
	}
	if entry.Action == "" || entry.Result == "" {
		return PluginAuditEntry{}, errors.New("store: audit action and result are required")
	}
	if entry.TS.IsZero() {
		entry.TS = time.Now().UTC()
	}
	detail := entry.Detail
	if len(detail) == 0 {
		detail = json.RawMessage(`{}`)
	}
	err := b.withControlWriteTx(ctx, func(tx storage.Tx) error {
		var auditID int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(audit_id), 0) + 1 FROM plugin_audit`).Scan(&auditID); err != nil {
			return fmt.Errorf("store: allocate plugin audit id: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO plugin_audit (audit_id, ts, tenant_id, actor, plugin_id, version, action, result, detail)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			auditID, entry.TS.UTC().UnixMicro(), entry.TenantID.String(), entry.Actor, entry.PluginID,
			entry.Version, entry.Action, entry.Result, string(detail)); err != nil {
			return fmt.Errorf("store: append plugin audit: %w", err)
		}
		entry.AuditID = auditID
		return nil
	})
	if err != nil {
		return PluginAuditEntry{}, err
	}
	entry.Detail = detail
	return entry, nil
}

func (b *sqliteBackend) listPluginAudit(ctx context.Context, tenantID uuid.UUID, pluginID string, after int64, limit int) ([]PluginAuditEntry, error) {
	if tenantID == uuid.Nil {
		return nil, errors.New("store: audit tenant id is required")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := b.control.Query(ctx,
		`SELECT audit_id, ts, tenant_id, actor, plugin_id, version, action, result, detail
		 FROM plugin_audit
		 WHERE tenant_id = $1
		   AND audit_id > $2
		   AND ($3 = '' OR plugin_id = $3)
		 ORDER BY audit_id
		 LIMIT $4`,
		tenantID.String(), after, pluginID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin audit: %w", err)
	}
	defer rows.Close()
	out := make([]PluginAuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry   PluginAuditEntry
			ts      int64
			tenant  string
			detail  string
			version string
			auditID int64
		)
		if err := rows.Scan(&auditID, &ts, &tenant, &entry.Actor, &entry.PluginID, &version, &entry.Action, &entry.Result, &detail); err != nil {
			return nil, fmt.Errorf("store: scan plugin audit: %w", err)
		}
		parsed, err := uuid.Parse(tenant)
		if err != nil {
			return nil, fmt.Errorf("store: plugin audit tenant %q: %w", tenant, err)
		}
		entry.AuditID = auditID
		entry.TS = microTime(ts)
		entry.TenantID = parsed
		entry.Version = version
		entry.Detail = json.RawMessage(detail)
		out = append(out, entry)
	}
	return out, rows.Err()
}

func scanPluginSQLite(row rowScanner) (PluginRecord, error) {
	var (
		record      PluginRecord
		tenant      string
		source      string
		manifest    string
		diagnostics string
		installedAt int64
		updatedAt   int64
		enabledAt   sql.NullInt64
		disabledAt  sql.NullInt64
	)
	if err := row.Scan(&tenant, &record.ID, &record.Version, &record.Kind, &record.State, &record.Bundled,
		&source, &manifest, &record.ContentHash, &record.Path, &diagnostics,
		&installedAt, &updatedAt, &enabledAt, &disabledAt); err != nil {
		return PluginRecord{}, err
	}
	parsed, err := uuid.Parse(tenant)
	if err != nil {
		return PluginRecord{}, fmt.Errorf("plugin tenant %q: %w", tenant, err)
	}
	record.TenantID = parsed
	record.Source = json.RawMessage(source)
	record.Manifest = json.RawMessage(manifest)
	if diagnostics != "" {
		if err := json.Unmarshal([]byte(diagnostics), &record.Diagnostics); err != nil {
			return PluginRecord{}, fmt.Errorf("decode diagnostics: %w", err)
		}
	}
	record.InstalledAt = microTime(installedAt)
	record.UpdatedAt = microTime(updatedAt)
	if enabledAt.Valid {
		t := microTime(enabledAt.Int64)
		record.EnabledAt = &t
	}
	if disabledAt.Valid {
		t := microTime(disabledAt.Int64)
		record.DisabledAt = &t
	}
	return record, nil
}

func microsOrNow(value time.Time) int64 {
	if value.IsZero() {
		return microsNow()
	}
	return value.UTC().UnixMicro()
}
