package placement

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	keelstore "github.com/jixoai/keel/internal/store"
)

// pgGate wires a gate over the real database with the production session check
// (the session must exist and must not be external).
func pgGate(t *testing.T, st *keelstore.Store, svc *Service, worker string) *Gate {
	t.Helper()
	gate, err := NewGate(GateOptions{
		Service:  svc,
		WorkerID: worker,
		SessionState: func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, bool, error) {
			owner, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
			if err != nil {
				return false, false, err
			}
			return exists, exists && owner == keelstore.StateOwnerExternal, nil
		},
	})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	return gate
}

func pgSession(t *testing.T, st *keelstore.Store, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	session := uuid.New()
	if err := st.CreateSession(context.Background(), tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func pgRunStatus(t *testing.T, st *keelstore.Store, tenant, session uuid.UUID) string {
	t.Helper()
	var status string
	// A released terminal Run is no longer the session head (the successor, if
	// any, takes the head pointer), so read the newest row for the session.
	if err := st.ControlDB().QueryRow(context.Background(),
		`SELECT status FROM runs
		  WHERE tenant_id = $1 AND session_id = $2
		  ORDER BY updated_at DESC, run_id DESC LIMIT 1`,
		tenant, session).Scan(&status); err != nil {
		t.Fatalf("read run status: %v", err)
	}
	return status
}

// TestPGGateAutoPlacesAndAdmits is the production gate path against PostgreSQL:
// an unplaced session lands in the strategy group and its first run is stamped
// with that group.
func TestPGGateAutoPlacesAndAdmits(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	session := pgSession(t, st, tenant)
	gate := pgGate(t, st, svc, "runtime-gate")

	admission, err := gate.Admit(ctx, tenant, session)
	if err != nil {
		t.Fatalf("gate admit: %v", err)
	}
	if admission.AlreadyActive || admission.GroupID == uuid.Nil {
		t.Fatalf("admission = %+v, want a new run in a group", admission)
	}
	group, err := svc.GetGroup(ctx, tenant, admission.GroupID)
	if err != nil {
		t.Fatalf("get group: %v", err)
	}
	if group.Name != PackDefaultGroupName {
		t.Fatalf("group = %q, want %q", group.Name, PackDefaultGroupName)
	}
	placement, err := svc.Store().GetPlacement(ctx, tenant, session)
	if err != nil {
		t.Fatalf("get placement: %v", err)
	}
	if placement.WorkerID != "runtime-gate" {
		t.Fatalf("placement worker = %q, want runtime-gate", placement.WorkerID)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND session_id = $2 AND group_id = $3
	                          AND status = 'pending'`, tenant, session, admission.GroupID); n != 1 {
		t.Fatalf("stamped pending runs = %d, want 1", n)
	}

	// A second input for the same session keeps one slot.
	again, err := gate.Admit(ctx, tenant, session)
	if err != nil {
		t.Fatalf("second gate admit: %v", err)
	}
	if !again.AlreadyActive || again.ActiveTenant != 1 {
		t.Fatalf("second admission = %+v, want already-active with one run", again)
	}
}

// TestPGGateConcurrentAdmissionsNoOversell includes the ensure-placement step in
// the race: every session is placed already, and exactly the group limit wins.
func TestPGGateConcurrentAdmissionsNoOversell(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-gate-race", 3)
	gate := pgGate(t, st, svc, "runtime-gate")
	const attempts = 16
	sessions := make([]uuid.UUID, attempts)
	for i := range sessions {
		sessions[i] = pgSession(t, st, tenant)
		mustJoin(t, svc, tenant, sessions[i], group.GroupID, "runtime-gate", time.Minute)
	}
	var admitted, queued, untyped atomic.Int32
	errs := make(chan error, attempts)
	var wg sync.WaitGroup
	for _, session := range sessions {
		session := session
		wg.Add(1)
		go func() {
			defer wg.Done()
			admission, err := gate.Admit(ctx, tenant, session)
			switch {
			case err != nil:
				untyped.Add(1)
				errs <- err
			case admission.Queued:
				queued.Add(1)
			default:
				admitted.Add(1)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("untyped gate admission error: %v", err)
	}
	if admitted.Load() != 3 || queued.Load() != attempts-3 || untyped.Load() != 0 {
		t.Fatalf("admitted=%d queued=%d untyped=%d, want 3/%d/0",
			admitted.Load(), queued.Load(), untyped.Load(), attempts-3)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND group_id = $2
	                          AND status IN ('pending','running')`, tenant, group.GroupID); n != 3 {
		t.Fatalf("active group runs = %d, want 3", n)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND group_id = $2 AND status = 'queued'`,
		tenant, group.GroupID); n != attempts-3 {
		t.Fatalf("queued group runs = %d, want %d", n, attempts-3)
	}
}

// TestPGReleaseRunSparesACommittedInput pins the release guard: only a pending
// run with no unread input is dropped.
func TestPGReleaseRunSparesACommittedInput(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	session := pgSession(t, st, tenant)
	gate := pgGate(t, st, svc, "runtime-gate")
	if _, err := gate.Admit(ctx, tenant, session); err != nil {
		t.Fatalf("admit: %v", err)
	}

	// A successful input commit sets pending_input in the same transaction that
	// appends the message. A later release must not drop that queued run.
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE runs SET pending_input = true WHERE tenant_id = $1 AND session_id = $2`,
		tenant, session); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReleaseRun(ctx, tenant, session); err != nil {
		t.Fatalf("release committed: %v", err)
	}
	if got := pgRunStatus(t, st, tenant, session); got != RunStatusPending {
		t.Fatalf("committed run after release = %q, want pending", got)
	}

	// An abandoned reservation has no unread input and is dropped, freeing the
	// slot (it is not claimable anymore).
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE runs SET pending_input = false WHERE tenant_id = $1 AND session_id = $2`,
		tenant, session); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReleaseRun(ctx, tenant, session); err != nil {
		t.Fatalf("release abandoned: %v", err)
	}
	if got := pgRunStatus(t, st, tenant, session); got != RunStatusDone {
		t.Fatalf("abandoned run after release = %q, want done", got)
	}
}

// TestPGAdmitAdoptsAnUnstampedPendingRow is the regression guard for the old
// selfActive shortcut, on the real runs table: the kernel's edge wake creates a
// pending row with a NULL group, and admission must still charge the group.
func TestPGAdmitAdoptsAnUnstampedPendingRow(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-unstamped", 1)
	filler, legacy := pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{filler, legacy} {
		mustJoin(t, svc, tenant, session, group.GroupID, "runtime-gate", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: filler}); err != nil {
		t.Fatalf("fill group: %v", err)
	}
	// The kernel wake inserts the run row before placement admits it: pending,
	// group_id NULL.
	if err := st.EnqueueRun(ctx, tenant, legacy); err != nil {
		t.Fatal(err)
	}

	queued, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: legacy})
	if err != nil {
		t.Fatalf("unstamped pending admission: %v", err)
	}
	if !queued.Queued || queued.QueuePosition != 1 {
		t.Fatalf("unstamped pending admission = %+v, want queued at position 1", queued)
	}

	// Free the group: the queued row is promoted (FIFO) and stamped with the
	// group; the tenant slot accounting is unchanged.
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE runs SET status = 'done', queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL WHERE tenant_id = $1 AND session_id = $2`,
		tenant, filler); err != nil {
		t.Fatal(err)
	}
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: legacy})
	if err != nil {
		t.Fatalf("adopt unstamped pending run: %v", err)
	}
	if admission.Queued || admission.GroupID != group.GroupID {
		t.Fatalf("adoption = %+v, want an admitted run in %s", admission, group.GroupID)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND session_id = $2 AND group_id = $3`,
		tenant, legacy, group.GroupID); n != 1 {
		t.Fatalf("adopted run rows with group = %d, want 1", n)
	}
}
