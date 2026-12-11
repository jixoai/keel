package store

// Board channel display/archive metadata (issue #187): the additive table is
// keyed by the board's immutable channel path and defaults to "no display name,
// not archived" when a row is absent.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBoardChannelMetaLifecycleSQLite(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "board-channel-meta"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	if _, err := st.GetBoardChannelMeta(ctx, tenant, "frontdesk"); !errors.Is(err, ErrBoardChannelMetaNotFound) {
		t.Fatalf("missing metadata err = %v, want ErrBoardChannelMetaNotFound", err)
	}

	at := time.Now().UTC().Truncate(time.Microsecond)
	created, err := st.UpsertBoardChannelMeta(ctx, BoardChannelMeta{
		TenantID: tenant, Channel: "frontdesk", DisplayName: "前台", ArchivedAt: &at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if created.DisplayName != "前台" || created.ArchivedAt == nil {
		t.Fatalf("created = %+v", created)
	}

	got, err := st.GetBoardChannelMeta(ctx, tenant, "frontdesk")
	if err != nil || got.DisplayName != "前台" || got.ArchivedAt == nil || !got.ArchivedAt.Equal(at) {
		t.Fatalf("get = %+v/%v", got, err)
	}

	// Restoring clears the archive mark but keeps the display name.
	restored, err := st.UpsertBoardChannelMeta(ctx, BoardChannelMeta{
		TenantID: tenant, Channel: "frontdesk", DisplayName: "前台", ArchivedAt: nil, UpdatedAt: at.Add(time.Second),
	})
	if err != nil || restored.ArchivedAt != nil || restored.DisplayName != "前台" {
		t.Fatalf("restore = %+v/%v", restored, err)
	}

	rows, err := st.ListBoardChannelMeta(ctx, tenant)
	if err != nil || len(rows) != 1 || rows[0].Channel != "frontdesk" {
		t.Fatalf("list = %+v/%v", rows, err)
	}

	other := uuid.New()
	if err := st.CreateTenant(ctx, other, "other"); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if rows, err := st.ListBoardChannelMeta(ctx, other); err != nil || len(rows) != 0 {
		t.Fatalf("tenant isolation = %+v/%v", rows, err)
	}
}
