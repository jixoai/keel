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

	return s.sqlite.getBoardChannelMeta(ctx, tenantID, channel)

}

// ListBoardChannelMeta reads every metadata row of a tenant. Rows are ordered
// by channel path, matching the board's own channel listing.
func (s *Store) ListBoardChannelMeta(ctx context.Context, tenantID uuid.UUID) ([]BoardChannelMeta, error) {
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("%w: tenant is required", ErrBoardChannelMetaNotFound)
	}

	return s.sqlite.listBoardChannelMeta(ctx, tenantID)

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

	return s.sqlite.upsertBoardChannelMeta(ctx, meta)

}
