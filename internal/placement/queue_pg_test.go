package placement

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	keelstore "github.com/jixoai/keel/internal/store"
)

func pgMemoryService(t *testing.T, st *keelstore.Store, estimator MemoryEstimator) *Service {
	t.Helper()
	svc, err := New(Options{Store: NewPGStore(st.ControlDB()), MemoryEstimator: estimator})
	if err != nil {
		t.Fatalf("new memory service: %v", err)
	}
	return svc
}

// TestPGQueueFIFOAndPromotionOnRelease pins the durable FIFO order and the
// release path on the real database: the head becomes pending, the next one
// moves to position 1, and the promoted row is the one the kernel may claim.
func TestPGQueueFIFOAndPromotionOnRelease(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-queue-fifo", 1)
	holder, second, third := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, second, third} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatalf("admit holder: %v", err)
	}
	q2, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: second})
	if err != nil || !q2.Queued || q2.QueuePosition != 1 {
		t.Fatalf("queue second = %+v err=%v, want position 1", q2, err)
	}
	q3, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: third})
	if err != nil || !q3.Queued || q3.QueuePosition != 2 {
		t.Fatalf("queue third = %+v err=%v, want position 2", q3, err)
	}

	// Release frees the unstarted holder and promotes the head in one
	// transaction.
	if err := svc.ReleaseRun(ctx, tenant, holder); err != nil {
		t.Fatalf("release holder: %v", err)
	}
	if status := pgRunStatus(t, st, tenant, holder); status != RunStatusDone {
		t.Fatalf("holder after release = %q, want done", status)
	}
	if status := pgRunStatus(t, st, tenant, second); status != RunStatusPending {
		t.Fatalf("second after release = %q, want pending (promoted)", status)
	}
	state, err := svc.QueueState(ctx, tenant, third)
	if err != nil || !state.Queued || state.Position != 1 {
		t.Fatalf("third queue state = %+v err=%v, want queued at position 1", state, err)
	}
	// Promotion happens once: the second row is no longer queued, so a repeated
	// sweep has nothing to promote.
	promoted, err := svc.PromoteQueued(ctx, tenant)
	if err != nil || len(promoted) != 0 {
		t.Fatalf("second promotion = %+v err=%v, want none", promoted, err)
	}
}

// TestPGQueuedRunIsNeverClaimable is the execution guard: the kernel's claim
// predicate must not match a queued row, and promotion is what makes it
// claimable.
func TestPGQueuedRunIsNeverClaimable(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-queue-claim", 1)
	holder, waiting := pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, waiting} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	kern := pgKernel(t, st)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting}); err != nil {
		t.Fatal(err)
	}

	scope := kernel.Scope{TenantID: tenant, SessionID: waiting}
	if _, err := kern.ClaimScope(ctx, scope, "w-claim", 30*time.Second); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of a queued run = %v, want ErrNoRunnable", err)
	}
	// The holder's attempt settles; promotion makes the queued row claimable.
	if err := svc.ReleaseRun(ctx, tenant, holder); err != nil {
		t.Fatalf("release holder: %v", err)
	}
	lease, err := kern.ClaimScope(ctx, scope, "w-claim", 30*time.Second)
	if err != nil {
		t.Fatalf("claim after promotion: %v", err)
	}
	if lease.Scope != scope {
		t.Fatalf("lease scope = %v, want %v", lease.Scope, scope)
	}
}

// TestPGQueuedReAdmissionCannotJumpTheQueue is the FIFO guard on the database:
// a repeated input for a later queued run promotes the earlier head instead.
func TestPGQueuedReAdmissionCannotJumpTheQueue(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-no-jump", 1)
	holder, first, second := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, first, second} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	for _, session := range []uuid.UUID{first, second} {
		if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session}); err != nil || !admission.Queued {
			t.Fatalf("queue %s = %+v err=%v", session, admission, err)
		}
	}
	// The holder settles without a promotion pass; then the later queued run
	// receives new input while a slot is free.
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE runs SET status = 'done', queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL WHERE tenant_id = $1 AND session_id = $2`,
		tenant, holder); err != nil {
		t.Fatal(err)
	}
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: second})
	if err != nil {
		t.Fatalf("re-admit second: %v", err)
	}
	if !admission.Queued || admission.QueuePosition != 1 {
		t.Fatalf("re-admitted second = %+v, want still queued at position 1", admission)
	}
	if status := pgRunStatus(t, st, tenant, first); status != RunStatusPending {
		t.Fatalf("first after re-admission = %q, want pending (the head keeps FIFO)", status)
	}
}

// TestPGUserMessageCommitKeepsAQueuedRunQueued pins the claim-time admission
// path on the real database: a user.message creates its immutable Run in the
// commit transaction, the first claim moves a pending head to queued/placement
// when the group is full, and later input queues behind that placement-queued
// head instead of bypassing it. Promotion is what makes the head claimable.
func TestPGUserMessageCommitKeepsAQueuedRunQueued(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-commit-queue", 1)
	holder, waiting := pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, waiting} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	kern := pgKernelWithAdmission(t, st, func(context.Context, uuid.UUID) (int, error) { return 0, nil })
	commit := func(session uuid.UUID, requestID string) kernel.Receipt {
		t.Helper()
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:      kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:       kernel.KindUserMessage,
			RequestID:  requestID,
			Payload:    []byte(`{"text":"` + requestID + `"}`),
			NativeEdge: true,
		})
		if err != nil {
			t.Fatalf("commit %s: %v", requestID, err)
		}
		return receipt
	}
	holderReceipt := commit(holder, "holder-1")
	holderLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: holder}, "w1", time.Minute)
	if err != nil {
		t.Fatalf("claim holder: %v", err)
	}

	commit(waiting, "queued-input-1")
	// No admission has run yet: the input owns a pending head Run.
	if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusPending {
		t.Fatalf("head after commit = %q, want pending before claim admission", status)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waiting}, "w1", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of pending head in full group = %v, want ErrNoRunnable", err)
	}
	if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusQueued {
		t.Fatalf("head after blocked claim = %q, want queued", status)
	}
	queued, err := svc.QueueState(ctx, tenant, waiting)
	if err != nil || !queued.Queued || queued.Position != 1 {
		t.Fatalf("queue state = %+v err=%v, want queued at 1", queued, err)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM run_attempts
	                        WHERE tenant_id = $1 AND run_id = (
	                            SELECT head_run_id FROM sessions WHERE tenant_id = $1 AND session_id = $2)`,
		tenant, waiting); n != 0 {
		t.Fatalf("blocked claim inserted %d attempts, want 0", n)
	}
	var pendingInput bool
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT r.pending_input FROM sessions s
		   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
		  WHERE s.tenant_id = $1 AND s.session_id = $2`,
		tenant, waiting).Scan(&pendingInput); err != nil {
		t.Fatal(err)
	}
	if !pendingInput {
		t.Fatal("the committed input on the head Run is not marked pending_input")
	}

	// A later input behind the placement-queued head still creates a session
	// queued successor; it must not create a pending bypass.
	commit(waiting, "queued-input-2")
	if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusQueued {
		t.Fatalf("head after second input = %q, want still queued", status)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND session_id = $2`, tenant, waiting); n != 2 {
		t.Fatalf("runs after second input = %d, want 2 immutable Runs", n)
	}
	if err := st.EnqueueRun(ctx, tenant, waiting); err != nil {
		t.Fatalf("repair enqueue: %v", err)
	}
	if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusQueued {
		t.Fatalf("head after repair enqueue = %q, want queued", status)
	}

	// The slot frees when the holder finishes; promotion makes the queued head
	// pending and the next claim starts it with its own input.
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: holderLease, Cursor: holderReceipt.Seq, ReadThrough: holderReceipt.Seq,
	}); err != nil {
		t.Fatalf("finish holder: %v", err)
	}
	promoted, err := svc.PromoteQueued(ctx, tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != waiting {
		t.Fatalf("promotion = %+v err=%v, want waiting promoted", promoted, err)
	}
	if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusPending {
		t.Fatalf("head after promotion = %q, want pending", status)
	}
	waitingLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waiting}, "w1", time.Minute)
	if err != nil {
		t.Fatalf("claim waiting after promotion: %v", err)
	}
	if !waitingLease.PendingInput {
		t.Fatalf("promoted claim = %+v, want pending input", waitingLease)
	}
}

// TestPGQueuedInputSurvivesALoweredQuota covers the durable-input promise on
// the database: a queued run's new input is accepted even after the tenant
// quota and the group memory budget are lowered under it.
func TestPGQueuedInputSurvivesALoweredQuota(t *testing.T) {
	st := pgPlacementStore(t)
	ctx := context.Background()
	limit := 2
	estimates := map[uuid.UUID]int64{}
	svc, err := New(Options{
		Store:           NewPGStore(st.ControlDB()),
		MemoryEstimator: estimator(estimates),
		TenantRunLimit:  func(context.Context, uuid.UUID) (int, error) { return limit, nil },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	tenant := pgTenant(t, st)
	group := memoryGroup(t, svc, tenant, "pg-lowered-queued", 1, 100)
	holder, waiting := pgSession(t, st, tenant), pgSession(t, st, tenant)
	estimates[holder], estimates[waiting] = 60, 30
	for _, session := range []uuid.UUID{holder, waiting} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	queued, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting})
	if err != nil || !queued.Queued {
		t.Fatalf("queue waiting = %+v err=%v", queued, err)
	}

	limit = 1
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE groups SET memory_limit_bytes = 60 WHERE tenant_id = $1 AND group_id = $2`,
		tenant, group.GroupID); err != nil {
		t.Fatal(err)
	}
	again, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting})
	if err != nil {
		t.Fatalf("re-admit queued under lowered ceilings: %v", err)
	}
	if !again.Queued || again.QueuePosition != 1 {
		t.Fatalf("re-admission = %+v, want the existing queue place", again)
	}
	// A new reservation is still refused by the hard ceilings (the tenant quota
	// is checked first and is spent).
	newcomer := pgSession(t, st, tenant)
	estimates[newcomer] = 1
	mustJoin(t, svc, tenant, newcomer, group.GroupID, "w1", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: newcomer}); !IsCapacity(err) {
		t.Fatalf("new admission under the lowered quota = %v, want a capacity refusal", err)
	}
}

// TestPGQueuedRunFollowsAPlacementMove: a queued row is re-homed to the group
// its placement now names, and promoted there when capacity allows.
func TestPGQueuedRunFollowsAPlacementMove(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "pg-move-a", 1)
	groupB := mustGroup(t, svc, tenant, "pg-move-b", 1)
	holder, moving := pgSession(t, st, tenant), pgSession(t, st, tenant)
	mustJoin(t, svc, tenant, holder, groupA.GroupID, "w1", time.Minute)
	mustJoin(t, svc, tenant, moving, groupA.GroupID, "w1", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: moving}); err != nil || !admission.Queued {
		t.Fatalf("queue moving = %+v err=%v", admission, err)
	}
	current, err := svc.Store().GetPlacement(ctx, tenant, moving)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Leave(ctx, LeaveRequest{
		TenantID: tenant, SessionID: moving, WorkerID: current.WorkerID, ExpectedEpoch: current.Epoch,
	}); err != nil {
		t.Fatalf("leave: %v", err)
	}
	mustJoin(t, svc, tenant, moving, groupB.GroupID, "w2", time.Minute)
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: moving})
	if err != nil {
		t.Fatalf("re-admit after the move: %v", err)
	}
	if admission.GroupID != groupB.GroupID || admission.Queued {
		t.Fatalf("admission after the move = %+v, want a run admitted in %s", admission, groupB.GroupID)
	}
	if status := pgRunStatus(t, st, tenant, moving); status != RunStatusPending {
		t.Fatalf("moved run status = %q, want pending", status)
	}
	var groupText string
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT group_id::text FROM runs WHERE tenant_id = $1 AND session_id = $2`,
		tenant, moving).Scan(&groupText); err != nil {
		t.Fatal(err)
	}
	if groupText != groupB.GroupID.String() {
		t.Fatalf("moved run group = %s, want %s", groupText, groupB.GroupID)
	}
}

func TestPGQueuedRunMoveToMemoryBoundedGroupRefreshesEstimate(t *testing.T) {
	st := pgPlacementStore(t)
	estimates := map[uuid.UUID]int64{}
	svc := pgMemoryService(t, st, estimator(estimates))
	ctx := context.Background()
	tenant := pgTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "pg-move-unbounded", 1)
	groupB := memoryGroup(t, svc, tenant, "pg-move-bounded", 1, 100)
	holder, moving := pgSession(t, st, tenant), pgSession(t, st, tenant)
	estimates[holder], estimates[moving] = 10, 20
	mustJoin(t, svc, tenant, holder, groupA.GroupID, "w1", time.Minute)
	mustJoin(t, svc, tenant, moving, groupA.GroupID, "w1", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	queued, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: moving})
	if err != nil || !queued.Queued {
		t.Fatalf("queue moving = %+v err=%v", queued, err)
	}
	current, err := svc.Store().GetPlacement(ctx, tenant, moving)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Leave(ctx, LeaveRequest{
		TenantID: tenant, SessionID: moving, WorkerID: current.WorkerID, ExpectedEpoch: current.Epoch,
	}); err != nil {
		t.Fatalf("leave: %v", err)
	}
	mustJoin(t, svc, tenant, moving, groupB.GroupID, "w2", time.Minute)
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: moving})
	if err != nil {
		t.Fatalf("re-admit after the move: %v", err)
	}
	if admission.GroupID != groupB.GroupID || admission.Queued {
		t.Fatalf("admission after the move = %+v, want it admitted in %s", admission, groupB.GroupID)
	}
	if admission.MemoryBytes != estimates[moving] {
		t.Fatalf("re-homed memory = %d, want the target group's estimate %d",
			admission.MemoryBytes, estimates[moving])
	}
}

// TestPGQueueETAKnownFromObservedDurations pins the ETA on the database: the
// group window comes from recorded attempts, and no history stays unknown.
func TestPGQueueETAKnownFromObservedDurations(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-eta", 1)
	holder, waiting := pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, waiting} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	before, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting})
	if err != nil || before.ETA.Known {
		t.Fatalf("ETA before observation = %+v err=%v, want unknown", before.ETA, err)
	}
	for i := 0; i < 3; i++ {
		if err := svc.ObserveRunDuration(ctx, tenant, holder, 4*time.Second); err != nil {
			t.Fatalf("observe duration: %v", err)
		}
	}
	state, err := svc.QueueState(ctx, tenant, waiting)
	if err != nil {
		t.Fatal(err)
	}
	if !state.ETA.Known || state.ETA.Wait != 4*time.Second || state.ETA.Samples != 3 || state.ETA.Basis != "group" {
		t.Fatalf("ETA = %+v, want known 4s from 3 group samples", state.ETA)
	}
	// Samples are pruned to the retention bound; the ETA still reads a window.
	for i := 0; i < ETASampleRetention+10; i++ {
		if err := svc.ObserveRunDuration(ctx, tenant, holder, time.Duration(i+1)*time.Second); err != nil {
			t.Fatalf("observe duration: %v", err)
		}
	}
	if n := pgCount(t, st, `SELECT count(*) FROM run_duration_samples
	                        WHERE tenant_id = $1 AND group_id = $2`, tenant, group.GroupID); n > ETASampleRetention {
		t.Fatalf("retained samples = %d, want <= %d", n, ETASampleRetention)
	}
}

// TestPGQueueNeverBypassesTheTenantQuota: with the tenant quota spent, the
// second run is a hard 429 and leaves no queued row behind.
func TestPGQueueNeverBypassesTheTenantQuota(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 1)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-queue-quota", 1)
	first, second := pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{first, second} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: first}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: second})
	var capacity *CapacityError
	if !errors.As(err, &capacity) || capacity.Reason != CapacityTenant {
		t.Fatalf("spent-quota admission = %v, want the tenant refusal", err)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND session_id = $2 AND status = 'queued'`,
		tenant, second); n != 0 {
		t.Fatalf("tenant quota refusal wrote %d queued rows, want 0", n)
	}
}

// TestPGPackMemoryBudgetAcrossGroups pins the pack strategy on real group rows:
// a session goes to the group with the smallest leftover, and the estimate is
// recorded on the run row so the next packing decision sees it.
func TestPGPackMemoryBudgetAcrossGroups(t *testing.T) {
	st := pgPlacementStore(t)
	estimates := map[uuid.UUID]int64{}
	svc := pgMemoryService(t, st, estimator(estimates))
	ctx := context.Background()
	tenant := pgTenant(t, st)
	memoryGroup(t, svc, tenant, "pack-a", 10, 100)
	memoryGroup(t, svc, tenant, "pack-b", 10, 100)
	a, b, c := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
	estimates[a], estimates[b], estimates[c] = 60, 50, 30
	for _, session := range []uuid.UUID{a, b, c} {
		claimInto(t, svc, tenant, session)
		if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session}); err != nil {
			t.Fatalf("admit %s: %v", session, err)
		}
	}
	var groupA, groupB uuid.UUID
	for _, group := range mustListGroups(t, svc, tenant) {
		switch group.Name {
		case "pack-a":
			groupA = group.GroupID
		case "pack-b":
			groupB = group.GroupID
		}
	}
	if groupA == uuid.Nil || groupB == uuid.Nil {
		t.Fatalf("pack groups missing: %s/%s", groupA, groupB)
	}
	// a (60) lands in pack-a; b (50) cannot fit pack-a and lands in pack-b; c (30)
	// leaves pack-a with 10 bytes and pack-b with 20, so best fit picks pack-a.
	if used := pgMemoryUsed(t, st, tenant, groupA); used != 90 {
		t.Fatalf("pack-a memory = %d, want 90 (60 + 30)", used)
	}
	if used := pgMemoryUsed(t, st, tenant, groupB); used != 50 {
		t.Fatalf("pack-b memory = %d, want 50", used)
	}
}

func pgMemoryUsed(t *testing.T, st *keelstore.Store, tenant, group uuid.UUID) int64 {
	t.Helper()
	var used int64
	if err := st.ControlDB().QueryRow(context.Background(),
		`SELECT COALESCE(sum(memory_bytes), 0) FROM runs
		  WHERE tenant_id = $1 AND group_id = $2 AND status IN ('pending', 'running')`,
		tenant, group).Scan(&used); err != nil {
		t.Fatalf("sum group memory: %v", err)
	}
	return used
}

// TestPGMemoryEstimateUnavailableOnAdmission is the typed failure on the real
// database: a memory-bounded group without an estimator refuses, writes nothing,
// and never invents a budget.
func TestPGMemoryEstimateUnavailableOnAdmission(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := memoryGroup(t, svc, tenant, "pg-memory-unsupported", 2, 64<<20)
	session := pgSession(t, st, tenant)
	mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	_, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session})
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) || unsupported.Reason != ReasonMemoryEstimateUnavailable {
		t.Fatalf("memory admission without an estimate = %v, want the typed unsupported failure", err)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs WHERE tenant_id = $1 AND session_id = $2`,
		tenant, session); n != 0 {
		t.Fatalf("unsupported admission wrote %d run rows, want 0", n)
	}
}

func mustListGroups(t *testing.T, svc *Service, tenant uuid.UUID) []Group {
	t.Helper()
	groups, err := svc.ListGroups(context.Background(), tenant)
	if err != nil {
		t.Fatalf("list groups: %v", err)
	}
	return groups
}

// TestPGQueuedHeadGetsAFreeSlotBeforeANewAdmission is the database half of the
// crash/reconfigure fairness guard: a queued head is promoted before a new
// admission may take the free slot the crashed holder left behind.
func TestPGQueuedHeadGetsAFreeSlotBeforeANewAdmission(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-fifo-window", 1)
	holder, head, newcomer := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, head, newcomer} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatalf("admit holder: %v", err)
	}
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: head}); err != nil || !admission.Queued {
		t.Fatalf("queue head = %+v err=%v", admission, err)
	}
	// The crash/reconfigure window: the holder's row is terminal, but no
	// settlement/release promoted the queue yet.
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE runs SET status = 'done', queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL WHERE tenant_id = $1 AND session_id = $2`,
		tenant, holder); err != nil {
		t.Fatalf("settle holder directly: %v", err)
	}
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: newcomer})
	if err != nil {
		t.Fatalf("admit newcomer: %v", err)
	}
	if !admission.Queued || admission.QueuePosition != 1 {
		t.Fatalf("newcomer = %+v, want queued behind the head", admission)
	}
	if status := pgRunStatus(t, st, tenant, head); status != RunStatusPending {
		t.Fatalf("queued head = %q, want promoted before the newcomer", status)
	}
	if status := pgRunStatus(t, st, tenant, newcomer); status != RunStatusQueued {
		t.Fatalf("newcomer = %q, want queued (never the head's slot)", status)
	}
}

// TestPGRunSettledOnlySamplesCompletedAttempts pins the ETA sample rule on the
// real table: abandoned, finish_error, failed, cancelled and superseded
// attempts free the slot but write no run_duration_samples row; only a
// completed ("done") attempt feeds the average.
func TestPGRunSettledOnlySamplesCompletedAttempts(t *testing.T) {
	st := pgPlacementStore(t)
	svc := pgService(t, st, 0)
	ctx := context.Background()
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-eta-rule", 1)
	session := pgSession(t, st, tenant)
	mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session}); err != nil {
		t.Fatal(err)
	}
	gate := memGate(t, svc, "runtime-1", newTestSessions(true).state)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	sampleCount := func() int {
		return pgCount(t, st, `SELECT count(*) FROM run_duration_samples
		                        WHERE tenant_id = $1 AND group_id = $2`, tenant, group.GroupID)
	}
	for _, status := range []string{"abandoned", "finish_error", "failed", "cancelled", "superseded"} {
		gate.RunSettled(ctx, scope, status, 3*time.Second)
		if n := sampleCount(); n != 0 {
			t.Fatalf("%s attempt wrote %d ETA samples, want 0", status, n)
		}
	}
	gate.RunSettled(ctx, scope, kernel.RunSummaryDone, 9*time.Second)
	if n := sampleCount(); n != 1 {
		t.Fatalf("completed attempt wrote %d ETA samples, want 1", n)
	}
}

// TestPGUserMessageWakeOfATerminalRunJoinsTheQueue pins claim-time admission
// after a completed Run: the new user.message creates a new immutable Pending
// Run, claim admission blocks it with tenant_quota when the tenant quota is
// spent, promotion re-checks the quota, and after a holder settles the Run is
// promoted and claimed normally.
func TestPGUserMessageWakeOfATerminalRunJoinsTheQueue(t *testing.T) {
	st := pgPlacementStore(t)
	ctx := context.Background()
	var limit atomic.Int64
	limit.Store(2)
	limitFn := func(context.Context, uuid.UUID) (int, error) { return int(limit.Load()), nil }
	svc, err := New(Options{
		Store:          NewPGStore(st.ControlDB()),
		TenantRunLimit: limitFn,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	tenant := pgTenant(t, st)
	group := mustGroup(t, svc, tenant, "pg-wake-terminal", 2)
	first, second, waking := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
	for _, session := range []uuid.UUID{first, second, waking} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	kern := pgKernelWithAdmission(t, st, limitFn)
	commit := func(session uuid.UUID, requestID string) kernel.Receipt {
		t.Helper()
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:     kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:      kernel.KindUserMessage,
			RequestID: requestID,
			Payload:   []byte(`{"text":"` + requestID + `"}`),
		})
		if err != nil {
			t.Fatalf("commit %s: %v", requestID, err)
		}
		return receipt
	}
	// Finish one Run in the waking session so its next input is a new Run.
	wakeFirst := commit(waking, "wake-first")
	wakeLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waking}, "w1", time.Minute)
	if err != nil {
		t.Fatalf("claim waking first: %v", err)
	}
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: wakeLease, Cursor: wakeFirst.Seq, ReadThrough: wakeFirst.Seq,
	}); err != nil {
		t.Fatalf("finish waking first: %v", err)
	}

	firstReceipt := commit(first, "holder-first-1")
	firstLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: first}, "w1", time.Minute)
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	commit(second, "holder-second-1")
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: second}, "w1", time.Minute); err != nil {
		t.Fatalf("claim second: %v", err)
	}

	// The wake creates a new Pending Run; the first claim sees the spent tenant
	// quota and moves it to queued/placement with block reason tenant_quota.
	commit(waking, "wake-terminal-1")
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waking}, "w1", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim under spent quota = %v, want ErrNoRunnable", err)
	}
	if status := pgRunStatus(t, st, tenant, waking); status != RunStatusQueued {
		t.Fatalf("woken run after admission block = %q, want queued", status)
	}
	var blockReason string
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT r.queue_block_reason FROM sessions s
		   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
		  WHERE s.tenant_id = $1 AND s.session_id = $2`,
		tenant, waking).Scan(&blockReason); err != nil {
		t.Fatal(err)
	}
	if blockReason != "tenant_quota" {
		t.Fatalf("block reason = %q, want tenant_quota", blockReason)
	}
	if n := pgCount(t, st, `SELECT count(*) FROM runs
	                        WHERE tenant_id = $1 AND status IN ('pending','running')`, tenant); n != 2 {
		t.Fatalf("active runs after the blocked claim = %d, want 2", n)
	}

	// Give the group a third slot while the tenant quota (2) is spent by the two
	// holders: promotion must re-check the quota and keep the woken row queued.
	if _, err := st.ControlDB().Exec(ctx,
		`UPDATE groups SET max_concurrent_runs = 3 WHERE tenant_id = $1 AND group_id = $2`,
		tenant, group.GroupID); err != nil {
		t.Fatalf("reconfigure group: %v", err)
	}
	if promoted, err := svc.PromoteQueued(ctx, tenant); err != nil || len(promoted) != 0 {
		t.Fatalf("promotion under a spent quota = %+v err=%v, want none", promoted, err)
	}
	if status := pgRunStatus(t, st, tenant, waking); status != RunStatusQueued {
		t.Fatalf("woken run after a blocked promotion = %q, want queued", status)
	}

	// Settle the first holder through the kernel; the quota frees and the queued
	// wake is promoted, then claim admission admits it.
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: firstLease, Cursor: firstReceipt.Seq, ReadThrough: firstReceipt.Seq,
	}); err != nil {
		t.Fatalf("finish first holder: %v", err)
	}
	if promoted, err := svc.PromoteQueued(ctx, tenant); err != nil || len(promoted) != 1 || promoted[0].SessionID != waking {
		t.Fatalf("promotion after the release = %+v err=%v, want the woken run", promoted, err)
	}
	if status := pgRunStatus(t, st, tenant, waking); status != RunStatusPending {
		t.Fatalf("woken run after promotion = %q, want pending", status)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waking}, "w1", time.Minute); err != nil {
		t.Fatalf("claim woken run after promotion: %v", err)
	}
}

// TestPGPromotionRacingAUserMessageWakeDoesNotOversell runs promotion and a
// claim-time admission concurrently after the only slot frees under a quota of
// one. Both paths take the per-tenant placement advisory lock, so whichever
// wins, at most one Run ends active and the queued placement head is never
// promoted past the quota.
func TestPGPromotionRacingAUserMessageWakeDoesNotOversell(t *testing.T) {
	st := pgPlacementStore(t)
	ctx := context.Background()
	for iteration := 0; iteration < 8; iteration++ {
		tenant := pgTenant(t, st)
		var limit atomic.Int64
		limit.Store(1)
		limitFn := func(context.Context, uuid.UUID) (int, error) { return int(limit.Load()), nil }
		svc, err := New(Options{
			Store:          NewPGStore(st.ControlDB()),
			TenantRunLimit: limitFn,
		})
		if err != nil {
			t.Fatalf("iteration %d new service: %v", iteration, err)
		}
		group := mustGroup(t, svc, tenant, "pg-race-wake", 1)
		holder, waiting, waking := pgSession(t, st, tenant), pgSession(t, st, tenant), pgSession(t, st, tenant)
		for _, session := range []uuid.UUID{holder, waiting, waking} {
			mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
		}
		kern := pgKernelWithAdmission(t, st, limitFn)
		commit := func(session uuid.UUID, requestID string) kernel.Receipt {
			t.Helper()
			receipt, err := kern.Commit(ctx, kernel.CommitRequest{
				Scope:     kernel.Scope{TenantID: tenant, SessionID: session},
				Kind:      kernel.KindUserMessage,
				RequestID: requestID,
				Payload:   []byte(`{"text":"` + requestID + `"}`),
			})
			if err != nil {
				t.Fatalf("iteration %d commit %s: %v", iteration, requestID, err)
			}
			return receipt
		}
		holderReceipt := commit(holder, "race-holder")
		holderLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: holder}, "w1", time.Minute)
		if err != nil {
			t.Fatalf("iteration %d claim holder: %v", iteration, err)
		}
		commit(waiting, "race-waiting")
		if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waiting}, "w1", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
			t.Fatalf("iteration %d claim waiting = %v, want ErrNoRunnable", iteration, err)
		}
		if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusQueued {
			t.Fatalf("iteration %d waiting after blocked claim = %q, want queued", iteration, status)
		}
		// The waking input creates a Pending head; it does not reserve a slot yet.
		commit(waking, "race-waking")
		if err := kern.Finish(ctx, kernel.FinishRequest{
			Lease: holderLease, Cursor: holderReceipt.Seq, ReadThrough: holderReceipt.Seq,
		}); err != nil {
			t.Fatalf("iteration %d finish holder: %v", iteration, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var promoteErr, claimErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, promoteErr = svc.PromoteQueued(ctx, tenant)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, claimErr = kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: waking}, "w1", time.Minute)
		}()
		close(start)
		wg.Wait()
		if promoteErr != nil {
			t.Fatalf("iteration %d promotion: %v", iteration, promoteErr)
		}
		if claimErr != nil {
			t.Fatalf("iteration %d claim waking: %v", iteration, claimErr)
		}
		if n := pgCount(t, st, `SELECT count(*) FROM runs
		                        WHERE tenant_id = $1 AND status IN ('pending','running')`, tenant); n != 1 {
			t.Fatalf("iteration %d active runs = %d, want 1 (the waking claim)", iteration, n)
		}
		if status := pgRunStatus(t, st, tenant, waiting); status != RunStatusQueued {
			t.Fatalf("iteration %d waiting = %q, want queued (no oversell)", iteration, status)
		}
		if status := pgRunStatus(t, st, tenant, waking); status != RunStatusRunning {
			t.Fatalf("iteration %d waking = %q, want running", iteration, status)
		}
	}
}
