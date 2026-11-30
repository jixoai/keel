//go:build sqlite

package wiring

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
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

// TestSQLiteGatedCommitterWithKernelStore is the end-to-end lite admission
// path: the shipped GatedCommitter wraps a REAL kernel.SQLiteStore, one group
// slot is shared by two sessions, and the kernel's edge wake must keep the
// queued run queued until placement promotion opens the gate. It also proves
// the kernel sees the placement rows the gate wrote (same tenant file, same
// writer lock) rather than a parallel accounting.
func TestSQLiteGatedCommitterWithKernelStore(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)

	log, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("new sqlite kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	rt, err := New(Config{
		Store:                    st,
		Kernel:                   kern,
		WorkerID:                 "lite-edge",
		DefaultMaxConcurrentRuns: 1,
	})
	if err != nil {
		t.Fatalf("wiring over SQLite: %v", err)
	}

	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lite-edge-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	first, second := uuid.New(), uuid.New()
	for _, session := range []uuid.UUID{first, second} {
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session: %v", err)
		}
	}
	commit := func(session uuid.UUID, requestID string) kernel.Receipt {
		t.Helper()
		receipt, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
			Scope:      kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:       kernel.KindUserMessage,
			RequestID:  requestID,
			Payload:    []byte(`{"text":"hello"}`),
			NativeEdge: true,
		})
		if err != nil {
			t.Fatalf("edge commit %s: %v", requestID, err)
		}
		return receipt
	}
	firstReceipt := commit(first, "lite-edge-1")
	admission, err := rt.Gate.Service().QueueState(ctx, tenant, first)
	if err != nil || admission.Queued {
		t.Fatalf("first session queue state = %+v err=%v, want not queued", admission, err)
	}
	firstScope := kernel.Scope{TenantID: tenant, SessionID: first}
	firstLease, err := kern.ClaimScope(ctx, firstScope, "runtime-a", time.Minute)
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}

	// The second input is admitted as a durable queue entry (the group's one
	// slot is held by the running first attempt) and the kernel wake must not
	// bypass promotion.
	commit(second, "lite-edge-2")
	queued, err := rt.Gate.QueueState(ctx, tenant, second)
	if err != nil || !queued.Queued || queued.Position != 1 {
		t.Fatalf("second session queue state = %+v err=%v, want queued at 1", queued, err)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: second}, "runtime-b", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of a queued woken run = %v, want ErrNoRunnable", err)
	}

	// The first attempt settles through the real kernel store (it read exactly
	// its own input), freeing the group slot. The recovery sweep promotes the
	// queue head, and the promoted run is then claimable through the kernel.
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease:       firstLease,
		Cursor:      firstReceipt.Seq,
		ReadThrough: firstReceipt.Seq,
	}); err != nil {
		t.Fatalf("finish first: %v", err)
	}
	promoted, err := rt.Gate.SweepQueues(ctx)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != second {
		t.Fatalf("queue sweep = %+v err=%v, want the second session promoted", promoted, err)
	}
	lease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: second}, "runtime-b", time.Minute)
	if err != nil {
		t.Fatalf("claim after promotion: %v", err)
	}
	if !lease.PendingInput || lease.Scope.SessionID != second {
		t.Fatalf("promoted lease = %+v, want the second session with pending input", lease)
	}
}
