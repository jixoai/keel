package store

// SQLite implementation of board channel administration metadata (issue
// #187). It mirrors internal/store/board_channel_meta.go one-for-one: TEXT
// UUIDs, INTEGER Unix microseconds for archived_at/updated_at, tenant_id first
// in the key.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) getBoardChannelMeta(ctx context.Context, tenantID uuid.UUID, channel string) (BoardChannelMeta, error) {
	var (
		meta       BoardChannelMeta
		rawTenant  string
		archivedAt sql.NullInt64
		updatedAt  int64
	)
	found := false
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		err := db.QueryRow(ctx,
			`SELECT tenant_id, channel, display_name, archived_at, updated_at
			   FROM board_channel_meta WHERE tenant_id = ?1 AND channel = ?2`,
			tenantID.String(), channel).
			Scan(&rawTenant, &meta.Channel, &meta.DisplayName, &archivedAt, &updatedAt)
		if err == nil {
			found = true
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("store: get board channel metadata: %w", err)
		}
		return nil
	})
	if err != nil {
		return BoardChannelMeta{}, err
	}
	if !found {
		return BoardChannelMeta{}, ErrBoardChannelMetaNotFound
	}
	parsed, err := uuid.Parse(rawTenant)
	if err != nil {
		return BoardChannelMeta{}, fmt.Errorf("store: scan board channel metadata tenant: %w", err)
	}
	meta.TenantID = parsed
	meta.UpdatedAt = microTime(updatedAt)
	if archivedAt.Valid {
		at := microTime(archivedAt.Int64)
		meta.ArchivedAt = &at
	}
	return meta, nil
}

func (b *sqliteBackend) listBoardChannelMeta(ctx context.Context, tenantID uuid.UUID) ([]BoardChannelMeta, error) {
	out := make([]BoardChannelMeta, 0, 16)
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		rows, err := db.Query(ctx,
			`SELECT tenant_id, channel, display_name, archived_at, updated_at
			   FROM board_channel_meta WHERE tenant_id = ?1 ORDER BY channel`,
			tenantID.String())
		if err != nil {
			return fmt.Errorf("store: list board channel metadata: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				meta       BoardChannelMeta
				rawTenant  string
				archivedAt sql.NullInt64
				updatedAt  int64
			)
			if err := rows.Scan(&rawTenant, &meta.Channel, &meta.DisplayName, &archivedAt, &updatedAt); err != nil {
				return fmt.Errorf("store: scan board channel metadata: %w", err)
			}
			parsed, err := uuid.Parse(rawTenant)
			if err != nil {
				return fmt.Errorf("store: scan board channel metadata tenant: %w", err)
			}
			meta.TenantID = parsed
			meta.UpdatedAt = microTime(updatedAt)
			if archivedAt.Valid {
				at := microTime(archivedAt.Int64)
				meta.ArchivedAt = &at
			}
			out = append(out, meta)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) upsertBoardChannelMeta(ctx context.Context, meta BoardChannelMeta) (BoardChannelMeta, error) {
	var archivedAt any
	if meta.ArchivedAt != nil {
		archivedAt = meta.ArchivedAt.UTC().UnixMicro()
	}
	updatedAt := meta.UpdatedAt.UTC().UnixMicro()
	err := b.withTenantWriteTx(ctx, meta.TenantID, func(tx storage.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO board_channel_meta (tenant_id, channel, display_name, archived_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5)
			 ON CONFLICT (tenant_id, channel) DO UPDATE
			   SET display_name = excluded.display_name,
			       archived_at = excluded.archived_at,
			       updated_at = excluded.updated_at`,
			meta.TenantID.String(), meta.Channel, meta.DisplayName, archivedAt, updatedAt)
		if err != nil {
			return fmt.Errorf("store: upsert board channel metadata: %w", err)
		}
		return nil
	})
	if err != nil {
		return BoardChannelMeta{}, err
	}
	meta.UpdatedAt = microTime(updatedAt)
	return meta, nil
}
