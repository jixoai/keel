//go:build sqlite

package wiring

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// TestNewBuildsSQLitePlacementStore pins the lite selection: a SQLite-backed
// store is wired to the tenant-file placement store (not refused, and not the
// PostgreSQL store), and the shipped gate admits a real session end to end.
func TestNewBuildsSQLitePlacementStore(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)

	rt, err := New(Config{Store: st, Kernel: nopCommitter{}, WorkerID: "sqlite-gate"})
	if err != nil {
		t.Fatalf("wiring over SQLite: %v", err)
	}
	if _, ok := rt.Service.Store().(*placement.SQLiteStore); !ok {
		t.Fatalf("placement store = %T, want *placement.SQLiteStore", rt.Service.Store())
	}

	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lite-wiring-"+tenant.String()[:8]); err != nil {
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
	if admission.AlreadyActive || admission.Queued || admission.GroupID == uuid.Nil {
		t.Fatalf("admission = %+v, want a new pending run in a group", admission)
	}
	group, err := rt.Service.GetGroup(ctx, tenant, admission.GroupID)
	if err != nil {
		t.Fatalf("get group: %v", err)
	}
	if group.Name != placement.PackDefaultGroupName {
		t.Fatalf("group name = %q, want %q", group.Name, placement.PackDefaultGroupName)
	}
	var status string
	err = st.TenantQuery(ctx, tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
		return r.QueryRow(ctx,
			`SELECT status FROM runs WHERE tenant_id = $1 AND session_id = $2`,
			tenant.String(), session.String()).Scan(&status)
	})
	if err != nil || status != placement.RunStatusPending {
		t.Fatalf("run after gate admit = %q err=%v, want pending", status, err)
	}
}
