package wiring

// PostgreSQL regression: the SQLite selection added in the lite slice must not
// change the PostgreSQL path. With a real DSN this asserts the wiring still
// builds a *placement.PGStore over the control database (and the gate still
// admits through it). Without KEEL_TEST_DSN the test is skipped, exactly like
// the PostgreSQL placement suite.

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/store"
)

func TestNewKeepsPGStoreForPostgresBackend(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open PG store: %v", err)
	}
	t.Cleanup(st.Close)
	rt, err := New(Config{Store: st, Kernel: nopCommitter{}, WorkerID: "pg-gate"})
	if err != nil {
		t.Fatalf("wiring over PostgreSQL: %v", err)
	}
	if _, ok := rt.Service.Store().(*placement.PGStore); !ok {
		t.Fatalf("placement store = %T, want *placement.PGStore", rt.Service.Store())
	}

	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "pg-wiring-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	admission, err := rt.Gate.Admit(ctx, tenant, session)
	if err != nil {
		t.Fatalf("gate admit: %v", err)
	}
	if admission.GroupID == uuid.Nil || admission.Queued {
		t.Fatalf("admission = %+v, want a new pending run in a group", admission)
	}
}
