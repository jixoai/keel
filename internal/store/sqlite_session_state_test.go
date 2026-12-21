package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// TestSQLiteSetSessionStateParity pins the sub-agent cancellation side effect on
// the tenant file: the restored SetSessionState path must actually write the
// session row (it used to hit the fail-closed PostgreSQL pool and fail).
func TestSQLiteSetSessionStateParity(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "session-state.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	if err := st.SetSessionState(ctx, tenant, session, "cancelled"); err != nil {
		t.Fatalf("set session state: %v", err)
	}
	info, err := st.GetSessionInfo(ctx, tenant, session)
	if err != nil || info.State != "cancelled" {
		t.Fatalf("session info = %+v err=%v, want cancelled", info, err)
	}
	// The write is scoped to the tenant: another tenant cannot change or even
	// observe this row through the same session id.
	if err := st.SetSessionState(ctx, uuid.New(), session, "done"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("foreign tenant state write = %v, want ErrNoSession", err)
	}
	if err := st.SetSessionState(ctx, tenant, uuid.New(), "done"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session state write = %v, want ErrNoSession", err)
	}
	if err := st.SetSessionState(ctx, tenant, session, "paused"); err == nil {
		t.Fatal("out-of-vocabulary state was accepted")
	}
}
