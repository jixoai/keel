package store

// The tenant transaction/read handles are SQLite-only. This test compiles in
// both modes and pins the fail-closed default: a Store without a SQLite backend
// (the PostgreSQL build, or the zero value) never opens a transaction for a
// caller that asks for the multi-call handle.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestTenantHandleRequiresSQLite(t *testing.T) {
	ctx := context.Background()
	var zero Store
	if _, err := zero.BeginTenantTransaction(ctx, uuid.New()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("BeginTenantTransaction on a non-SQLite Store = %v, want ErrUnsupported", err)
	}
	if err := zero.TenantRead(ctx, uuid.New(), func(TenantQuerier) error { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("TenantRead on a non-SQLite Store = %v, want ErrUnsupported", err)
	}
	if _, err := zero.BeginTenantTransaction(ctx, uuid.Nil); !errors.Is(err, ErrNoTenantScope) {
		t.Fatalf("nil tenant = %v, want ErrNoTenantScope", err)
	}
}
