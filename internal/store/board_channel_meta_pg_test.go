package store

// Board channel display/archive metadata on PostgreSQL (issue #187). The
// SQLite lifecycle lives in board_channel_meta_test.go; this proves the same
// upsert/clear/list contract through pgx, including the nullable timestamp.

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBoardChannelMetaLifecyclePG(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := Open(ctx, Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "board-channel-meta-pg"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	if _, err := st.GetBoardChannelMeta(ctx, tenant, "frontdesk"); !errors.Is(err, ErrBoardChannelMetaNotFound) {
		t.Fatalf("missing metadata err = %v, want ErrBoardChannelMetaNotFound", err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	created, err := st.UpsertBoardChannelMeta(ctx, BoardChannelMeta{
		TenantID: tenant, Channel: "frontdesk", DisplayName: "前台", ArchivedAt: &at, UpdatedAt: at,
	})
	if err != nil || created.ArchivedAt == nil || created.DisplayName != "前台" {
		t.Fatalf("upsert = %+v/%v", created, err)
	}
	got, err := st.GetBoardChannelMeta(ctx, tenant, "frontdesk")
	if err != nil || got.ArchivedAt == nil || !got.ArchivedAt.Equal(at) || got.DisplayName != "前台" {
		t.Fatalf("get = %+v/%v", got, err)
	}
	restored, err := st.UpsertBoardChannelMeta(ctx, BoardChannelMeta{
		TenantID: tenant, Channel: "frontdesk", DisplayName: "前台", ArchivedAt: nil, UpdatedAt: at.Add(time.Second),
	})
	if err != nil || restored.ArchivedAt != nil {
		t.Fatalf("restore = %+v/%v", restored, err)
	}
	rows, err := st.ListBoardChannelMeta(ctx, tenant)
	if err != nil || len(rows) != 1 || rows[0].Channel != "frontdesk" {
		t.Fatalf("list = %+v/%v", rows, err)
	}
}
