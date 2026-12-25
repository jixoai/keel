package store

// Board channel administration metadata (issue #187).
//
// The board log owns channels: their path is immutable and derived from the
// events (agent-board spec: 频道路径 MUST NOT 改变). Product management still
// needs a display name and an archive mark. Those are keel-side metadata, not a
// second channel truth: the (tenant_id, channel) key is the board's path, the
// board log remains the only source of channel existence, and this table only
// carries the two operator-managed fields. An archived channel keeps every
// message; the UI hides it from the active list, and the board content route is
// unchanged.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrBoardChannelMetaNotFound reports a missing metadata row.
var ErrBoardChannelMetaNotFound = errors.New("store: board channel metadata not found")

// BoardChannelMeta is one channel's keel-side display metadata.
type BoardChannelMeta struct {
	TenantID    uuid.UUID
	Channel     string
	DisplayName string
	ArchivedAt  *time.Time
	UpdatedAt   time.Time
}

// GetBoardChannelMeta reads one channel's metadata. A missing row is
// ErrBoardChannelMetaNotFound (the caller renders the default view).
func (s *Store) GetBoardChannelMeta(ctx context.Context, tenantID uuid.UUID, channel string) (BoardChannelMeta, error) {
	channel = strings.Trim(strings.TrimSpace(channel), "/")
	if tenantID == uuid.Nil || channel == "" {
		return BoardChannelMeta{}, fmt.Errorf("%w: tenant and channel are required", ErrBoardChannelMetaNotFound)
	}
	if s.sqlite != nil {
		return s.sqlite.getBoardChannelMeta(ctx, tenantID, channel)
	}
	var (
		meta       BoardChannelMeta
		archivedAt sql.NullTime
	)
	err := s.pool.QueryRow(ctx,
		`SELECT tenant_id, channel, display_name, archived_at, updated_at
		   FROM board_channel_meta WHERE tenant_id = $1 AND channel = $2`,
		tenantID, channel).Scan(&meta.TenantID, &meta.Channel, &meta.DisplayName, &archivedAt, &meta.UpdatedAt)
	if errors.Is(err, ErrNotFound) {
		return BoardChannelMeta{}, ErrBoardChannelMetaNotFound
	}
	if err != nil {
		return BoardChannelMeta{}, fmt.Errorf("store: get board channel metadata: %w", err)
	}
	if archivedAt.Valid {
		at := archivedAt.Time.UTC()
		meta.ArchivedAt = &at
	}
	return meta, nil
}

// ListBoardChannelMeta reads every metadata row of a tenant. Rows are ordered
// by channel path, matching the board's own channel listing.
func (s *Store) ListBoardChannelMeta(ctx context.Context, tenantID uuid.UUID) ([]BoardChannelMeta, error) {
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("%w: tenant is required", ErrBoardChannelMetaNotFound)
	}
	if s.sqlite != nil {
		return s.sqlite.listBoardChannelMeta(ctx, tenantID)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT tenant_id, channel, display_name, archived_at, updated_at
		   FROM board_channel_meta WHERE tenant_id = $1 ORDER BY channel`,
		tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list board channel metadata: %w", err)
	}
	defer rows.Close()
	out := make([]BoardChannelMeta, 0, 16)
	for rows.Next() {
		var (
			meta       BoardChannelMeta
			archivedAt sql.NullTime
		)
		if err := rows.Scan(&meta.TenantID, &meta.Channel, &meta.DisplayName, &archivedAt, &meta.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan board channel metadata: %w", err)
		}
		if archivedAt.Valid {
			at := archivedAt.Time.UTC()
			meta.ArchivedAt = &at
		}
		out = append(out, meta)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list board channel metadata: %w", err)
	}
	return out, nil
}

// UpsertBoardChannelMeta writes one channel's metadata. The caller has already
// authorized board.manage and validated that the channel exists in the board
// log. archivedAt nil means "not archived"; a non-nil value marks it.
func (s *Store) UpsertBoardChannelMeta(ctx context.Context, meta BoardChannelMeta) (BoardChannelMeta, error) {
	meta.Channel = strings.Trim(strings.TrimSpace(meta.Channel), "/")
	meta.DisplayName = strings.TrimSpace(meta.DisplayName)
	if meta.TenantID == uuid.Nil || meta.Channel == "" {
		return BoardChannelMeta{}, fmt.Errorf("store: board channel metadata needs a tenant and channel")
	}
	if len([]rune(meta.DisplayName)) > 200 {
		return BoardChannelMeta{}, fmt.Errorf("store: board channel display name is too long")
	}
	if meta.UpdatedAt.IsZero() {
		meta.UpdatedAt = time.Now().UTC()
	}
	if s.sqlite != nil {
		return s.sqlite.upsertBoardChannelMeta(ctx, meta)
	}
	var archivedAt *time.Time
	if meta.ArchivedAt != nil {
		at := meta.ArchivedAt.UTC()
		archivedAt = &at
	}
	var scannedArchived sql.NullTime
	err := s.pool.QueryRow(ctx,
		`INSERT INTO board_channel_meta (tenant_id, channel, display_name, archived_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (tenant_id, channel) DO UPDATE
		   SET display_name = EXCLUDED.display_name,
		       archived_at = EXCLUDED.archived_at,
		       updated_at = EXCLUDED.updated_at
		 RETURNING tenant_id, channel, display_name, archived_at, updated_at`,
		meta.TenantID, meta.Channel, meta.DisplayName, archivedAt, meta.UpdatedAt.UTC()).
		Scan(&meta.TenantID, &meta.Channel, &meta.DisplayName, &scannedArchived, &meta.UpdatedAt)
	if err != nil {
		return BoardChannelMeta{}, fmt.Errorf("store: upsert board channel metadata: %w", err)
	}
	if scannedArchived.Valid {
		at := scannedArchived.Time.UTC()
		meta.ArchivedAt = &at
	} else {
		meta.ArchivedAt = nil
	}
	return meta, nil
}
