package sessionstate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func openGuardStore(t *testing.T) (*store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "guard.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "guard"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return st, tenant, session
}

func freezeForGuard(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	_, changed, err := st.SetSessionFrozen(context.Background(), tenant, session, store.SessionFreezeOptions{
		Freeze:         true,
		ActorAccountID: uuid.New(),
		Scope:          "own",
		Reason:         "guard test",
		Now:            time.Now().UTC(),
	})
	if err != nil || !changed {
		t.Fatalf("freeze: changed=%v err=%v", changed, err)
	}
}

func TestRequireWritableStates(t *testing.T) {
	ctx := context.Background()
	st, tenant, session := openGuardStore(t)

	if err := RequireWritable(ctx, st, tenant, session); err != nil {
		t.Fatalf("writable session: %v", err)
	}
	if err := RequireWritable(ctx, st, tenant, uuid.New()); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("missing session error = %v, want ErrSessionNotFound", err)
	}
	if err := RequireWritable(ctx, nil, tenant, session); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil store error = %v, want ErrStoreUnavailable", err)
	}
}

func TestRequireWritableFrozen(t *testing.T) {
	ctx := context.Background()
	st, tenant, session := openGuardStore(t)
	freezeForGuard(t, st, tenant, session)
	if err := RequireWritable(ctx, st, tenant, session); !errors.Is(err, ErrSessionFrozen) {
		t.Fatalf("frozen session error = %v, want ErrSessionFrozen", err)
	}
}

// TestRequireWritableArchivedPrecedesFrozen is the precedence negative control:
// both facts are true, but the archived refusal must win.
func TestRequireWritableArchivedPrecedesFrozen(t *testing.T) {
	ctx := context.Background()
	st, tenant, session := openGuardStore(t)
	freezeForGuard(t, st, tenant, session)
	if found, err := st.ArchiveSession(ctx, tenant, session); err != nil || !found {
		t.Fatalf("archive: found=%v err=%v", found, err)
	}
	state, err := st.ReadSessionWriteState(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Archived || !state.Frozen() {
		t.Fatalf("state = %+v, want both archived and frozen", state)
	}
	if err := RequireWritable(ctx, st, tenant, session); !errors.Is(err, ErrSessionArchived) {
		t.Fatalf("both-state error = %v, want ErrSessionArchived", err)
	}
	if errors.Is(RequireWritable(ctx, st, tenant, session), ErrSessionFrozen) {
		t.Fatal("archived+frozen must not report frozen")
	}
}
