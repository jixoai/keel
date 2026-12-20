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
			`SELECT status FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), session.String()).Scan(&status)
	})
	if err != nil || status != placement.RunStatusPending {
		t.Fatalf("run after gate admit = %q err=%v, want pending", status, err)
	}
}

// TestSQLiteGatedCommitterWithKernelStore is the end-to-end lite admission
// path: the raw kernel edge committer creates the Run in the input transaction
// (no pre-input reservation), placement performs only the EnsurePlacement
// preflight, and the first claim applies the full admission contract (group
// slot, placement lease, worker identity). A full group queues the claimed Run
// as placement-queued; the sweep promotes it and a later claim starts it.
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

	log, err := kernel.NewSQLite(st, kernel.WithSQLitePlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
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
		if err := rt.Gate.Prepare(ctx, tenant, session); err != nil {
			t.Fatalf("placement preflight %s: %v", requestID, err)
		}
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
	firstLease, err := kern.ClaimScope(ctx, firstScope, "lite-edge", time.Minute)
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}

	// The second input creates its own pending Run. Claiming it while the group's
	// one slot is held by the first attempt applies claim admission and moves it
	// to queued/placement (no attempt, no side effect).
	commit(second, "lite-edge-2")
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: second}, "lite-edge", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of a queued placement run = %v, want ErrNoRunnable", err)
	}
	queued, err := rt.Gate.QueueState(ctx, tenant, second)
	if err != nil || !queued.Queued || queued.Position != 1 {
		t.Fatalf("second session queue state = %+v err=%v, want queued at 1", queued, err)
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
	lease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: second}, "lite-edge", time.Minute)
	if err != nil {
		t.Fatalf("claim after promotion: %v", err)
	}
	if !lease.PendingInput || lease.Scope.SessionID != second {
		t.Fatalf("promoted lease = %+v, want the second session with pending input", lease)
	}
}

// TestSQLiteRawKernelWakeQueuesTerminalGroupedRun is the end-to-end admission
// path for a fresh input after a completed Run: the new user.message creates a
// new immutable Pending Run (never reviving the terminal row), and claim
// admission moves it to queued/placement while another Run holds the group's
// only slot. The recovery sweep promotes it and the next claim starts it with
// its own pending input.
func TestSQLiteRawKernelWakeQueuesTerminalGroupedRun(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	log, err := kernel.NewSQLite(st, kernel.WithSQLitePlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new sqlite kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	rt, err := New(Config{
		Store:                    st,
		Kernel:                   kern,
		WorkerID:                 "lite-raw",
		DefaultMaxConcurrentRuns: 1,
	})
	if err != nil {
		t.Fatalf("wiring over SQLite: %v", err)
	}
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lite-raw-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	session, holder := uuid.New(), uuid.New()
	for _, s := range []uuid.UUID{session, holder} {
		if err := st.CreateSession(ctx, tenant, s); err != nil {
			t.Fatalf("create session: %v", err)
		}
		if err := rt.Gate.Prepare(ctx, tenant, s); err != nil {
			t.Fatalf("prepare placement: %v", err)
		}
	}
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	first, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "raw-wake-1",
		Payload: []byte(`{"text":"first"}`), NativeEdge: true,
	})
	if err != nil {
		t.Fatalf("first edge commit: %v", err)
	}
	lease, err := kern.ClaimScope(ctx, scope, "lite-raw", time.Minute)
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: lease, Cursor: first.Seq, ReadThrough: first.Seq,
	}); err != nil {
		t.Fatalf("finish first: %v", err)
	}

	// Occupy the group's one slot with an unrelated session.
	holderScope := kernel.Scope{TenantID: tenant, SessionID: holder}
	if _, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
		Scope: holderScope, Kind: kernel.KindUserMessage, RequestID: "raw-holder-1",
		Payload: []byte(`{"text":"holder"}`), NativeEdge: true,
	}); err != nil {
		t.Fatalf("holder commit: %v", err)
	}
	holderLease, err := kern.ClaimScope(ctx, holderScope, "lite-raw", time.Minute)
	if err != nil {
		t.Fatalf("claim holder: %v", err)
	}

	// The raw kernel commit creates a NEW pending Run; claim admission applies
	// the full placement plan and queues it because the group is full.
	second, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "raw-wake-2",
		Payload: []byte(`{"text":"second"}`),
	})
	if err != nil {
		t.Fatalf("raw kernel commit: %v", err)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("second seq = %d, want > %d", second.Seq, first.Seq)
	}
	if _, err := kern.ClaimScope(ctx, scope, "lite-raw", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of the admission-queued run = %v, want ErrNoRunnable", err)
	}
	queued, err := rt.Gate.QueueState(ctx, tenant, session)
	if err != nil || !queued.Queued || queued.Position != 1 {
		t.Fatalf("queue state after admission block = %+v err=%v, want queued at 1", queued, err)
	}
	// Settle the holder, then promote the blocked Run and claim it.
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: holderLease, Cursor: 1, ReadThrough: 1,
	}); err != nil {
		t.Fatalf("finish holder: %v", err)
	}
	promoted, err := rt.Gate.SweepQueues(ctx)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != session {
		t.Fatalf("queue sweep = %+v err=%v, want this session promoted", promoted, err)
	}
	reclaimed, err := kern.ClaimScope(ctx, scope, "lite-raw", time.Minute)
	if err != nil {
		t.Fatalf("claim after sweep: %v", err)
	}
	if !reclaimed.PendingInput || reclaimed.Scope.SessionID != session {
		t.Fatalf("promoted lease = %+v, want pending input for the session", reclaimed)
	}
}

func sqliteWiringRunFact(t *testing.T, st *store.Store, tenant, session uuid.UUID) (string, int64) {
	t.Helper()
	var (
		status string
		memory int64
	)
	if err := st.TenantQuery(context.Background(), tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
		return r.QueryRow(context.Background(),
			`SELECT r.status, r.memory_bytes FROM runs r
			   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			                  AND s.head_run_id = r.run_id
			  WHERE r.tenant_id = ?1 AND r.session_id = ?2`,
			tenant.String(), session.String()).Scan(&status, &memory)
	}); err != nil {
		t.Fatalf("read run fact: %v", err)
	}
	return status, memory
}

func sqliteWiringExpirePlacement(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	err := st.TenantTransaction(context.Background(), tenant, func(tx storage.Tx) error {
		_, err := tx.Exec(context.Background(),
			`UPDATE session_placement SET lease_until = ?3
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), session.String(), time.Now().Add(-time.Second).UnixMicro())
		return err
	})
	if err != nil {
		t.Fatalf("expire placement: %v", err)
	}
}

// TestSQLiteWiringBoundedGroupClaimPersistsEstimator is P1-3 end to end: an
// input Run is created with memory_bytes=0; claim admission resolves the wired
// MemoryEstimator (propagated to the kernel store by wiring.New), admits the
// Run in a memory-bounded group, and persists the estimate on the Run row.
func TestSQLiteWiringBoundedGroupClaimPersistsEstimator(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	log, err := kernel.NewSQLite(st, kernel.WithSQLitePlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new sqlite kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	rt, err := New(Config{
		Store:                    st,
		Kernel:                   kern,
		WorkerID:                 "lite-mem",
		DefaultMaxConcurrentRuns: 1,
		DefaultMemoryLimitBytes:  100,
		MemoryEstimator:          StaticMemoryEstimator(40),
	})
	if err != nil {
		t.Fatalf("wiring over SQLite: %v", err)
	}
	tenant := uuid.New()
	session := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lite-mem-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := rt.Gate.Prepare(ctx, tenant, session); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	receipt, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: tenant, SessionID: session},
		Kind:       kernel.KindUserMessage,
		RequestID:  "lite-mem-input",
		Payload:    []byte(`{"text":"bounded"}`),
		NativeEdge: true,
	})
	if err != nil {
		t.Fatalf("commit input: %v", err)
	}
	status, memory := sqliteWiringRunFact(t, st, tenant, session)
	if status != "pending" || memory != 0 {
		t.Fatalf("input run before claim = status %q memory %d, want pending/0", status, memory)
	}
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	firstLease, err := kern.ClaimScope(ctx, scope, "lite-mem", time.Minute)
	if err != nil {
		t.Fatalf("claim bounded input run: %v", err)
	}
	status, memory = sqliteWiringRunFact(t, st, tenant, session)
	if status != "running" || memory != 40 {
		t.Fatalf("claimed run = status %q memory %d, want running/40", status, memory)
	}
	if receipt.Seq == 0 {
		t.Fatalf("commit receipt seq = %d, want nonzero", receipt.Seq)
	}

	// A second input in the full bounded group is queued with its estimate
	// persisted; after the holder settles and the sweep promotes it, the next
	// claim admits it without losing the memory accounting.
	secondSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, secondSession); err != nil {
		t.Fatalf("create second session: %v", err)
	}
	if err := rt.Gate.Prepare(ctx, tenant, secondSession); err != nil {
		t.Fatalf("prepare second session: %v", err)
	}
	if _, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: tenant, SessionID: secondSession},
		Kind:       kernel.KindUserMessage,
		RequestID:  "lite-mem-input-2",
		Payload:    []byte(`{"text":"queued bounded"}`),
		NativeEdge: true,
	}); err != nil {
		t.Fatalf("commit second input: %v", err)
	}
	secondScope := kernel.Scope{TenantID: tenant, SessionID: secondSession}
	if _, err := kern.ClaimScope(ctx, secondScope, "lite-mem", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim queued bounded run = %v, want ErrNoRunnable", err)
	}
	if status, memory := sqliteWiringRunFact(t, st, tenant, secondSession); status != "queued" || memory != 40 {
		t.Fatalf("queued bounded run = status %q memory %d, want queued/40", status, memory)
	}
	if err := kern.Finish(ctx, kernel.FinishRequest{
		Lease: firstLease, Cursor: receipt.Seq, ReadThrough: receipt.Seq,
	}); err != nil {
		t.Fatalf("finish bounded holder: %v", err)
	}
	promoted, err := rt.Gate.SweepQueues(ctx)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != secondSession {
		t.Fatalf("sweep bounded queue = %+v err=%v, want second session promoted", promoted, err)
	}
	if _, err := kern.ClaimScope(ctx, secondScope, "lite-mem", time.Minute); err != nil {
		t.Fatalf("claim promoted bounded run: %v", err)
	}
	if status, memory := sqliteWiringRunFact(t, st, tenant, secondSession); status != "running" || memory != 40 {
		t.Fatalf("promoted bounded run = status %q memory %d, want running/40", status, memory)
	}
}

// TestSQLiteWiringPlacementLeaseRefreshAdoptionAndNonOwnerFilter is P0-1:
//   - a global claim by a non-owner leaves a live other-worker placement's Run
//     pending (no queued/pending bounce), then the owner claims and refreshes;
//   - an expired placement is adopted atomically by the claiming worker with a
//     new epoch and fresh lease (single worker and other worker);
//   - a missing placement blocks into placement_unavailable and the sweeper does
//     not promote it until placement is re-established.
func TestSQLiteWiringPlacementLeaseRefreshAdoptionAndNonOwnerFilter(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
		Backend: store.BackendSQLite,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	log, err := kernel.NewSQLite(st, kernel.WithSQLitePlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new sqlite kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	const placementTTL = time.Minute
	rt, err := New(Config{
		Store:    st,
		Kernel:   kern,
		WorkerID: "w-owner",
		LeaseTTL: placementTTL,
	})
	if err != nil {
		t.Fatalf("wiring over SQLite: %v", err)
	}
	svc := rt.Gate.Service()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lite-p0-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	newSession := func() uuid.UUID {
		session := uuid.New()
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session: %v", err)
		}
		return session
	}
	prepareCommit := func(session uuid.UUID, requestID string) {
		t.Helper()
		if err := rt.Gate.Prepare(ctx, tenant, session); err != nil {
			t.Fatalf("prepare %s: %v", requestID, err)
		}
		if _, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
			Scope:      kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:       kernel.KindUserMessage,
			RequestID:  requestID,
			Payload:    []byte(`{"text":"p0"}`),
			NativeEdge: true,
		}); err != nil {
			t.Fatalf("commit %s: %v", requestID, err)
		}
	}

	// Live non-owner holder: the global scan by another worker must not touch
	// this pending head; owner then claims and refreshes its placement lease.
	live := newSession()
	prepareCommit(live, "p0-live")
	if _, err := kern.Claim(ctx, "w-other", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("non-owner global claim = %v, want ErrNoRunnable", err)
	}
	if status, _ := sqliteWiringRunFact(t, st, tenant, live); status != "pending" {
		t.Fatalf("live non-owner pending run status = %q, want pending (no bounce)", status)
	}
	if state, err := rt.Gate.QueueState(ctx, tenant, live); err != nil || state.Queued {
		t.Fatalf("live non-owner queue state = %+v err=%v, want not queued", state, err)
	}
	before, err := svc.Store().GetPlacement(ctx, tenant, live)
	if err != nil {
		t.Fatalf("read live placement: %v", err)
	}
	ownerLease, err := kern.Claim(ctx, "w-owner", time.Minute)
	if err != nil || ownerLease.Scope.SessionID != live {
		t.Fatalf("owner global claim = %+v err=%v, want live session", ownerLease, err)
	}
	afterOwner, err := svc.Store().GetPlacement(ctx, tenant, live)
	if err != nil || afterOwner.WorkerID != "w-owner" || afterOwner.Epoch != before.Epoch ||
		!afterOwner.LeaseUntil.After(before.LeaseUntil) {
		t.Fatalf("owner placement after claim = %+v before=%+v err=%v, want refreshed same epoch", afterOwner, before, err)
	}

	// Single worker after placement TTL expiry: claim adopts the expired
	// placement itself with a new epoch instead of blocking/looping forever.
	single := newSession()
	prepareCommit(single, "p0-single")
	singleBefore, err := svc.Store().GetPlacement(ctx, tenant, single)
	if err != nil {
		t.Fatalf("read single placement: %v", err)
	}
	sqliteWiringExpirePlacement(t, st, tenant, single)
	singleLease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: single}, "w-owner", time.Minute)
	if err != nil {
		t.Fatalf("single worker post-TTL claim: %v", err)
	}
	singleAfter, err := svc.Store().GetPlacement(ctx, tenant, single)
	if err != nil || singleAfter.WorkerID != "w-owner" || singleAfter.Epoch != singleBefore.Epoch+1 ||
		!singleAfter.LeaseUntil.After(singleBefore.LeaseUntil) {
		t.Fatalf("single post-TTL placement = %+v before=%+v err=%v, want adopted epoch+1", singleAfter, singleBefore, err)
	}
	_ = singleLease

	// Other worker after placement TTL expiry: the expired placement is
	// atomically adopted (new epoch, worker, lease) by the global claimer.
	takeover := newSession()
	prepareCommit(takeover, "p0-takeover")
	takeBefore, err := svc.Store().GetPlacement(ctx, tenant, takeover)
	if err != nil {
		t.Fatalf("read takeover placement: %v", err)
	}
	sqliteWiringExpirePlacement(t, st, tenant, takeover)
	takeLease, err := kern.Claim(ctx, "w-takeover", time.Minute)
	if err != nil || takeLease.Scope.SessionID != takeover {
		t.Fatalf("takeover global claim = %+v err=%v, want expired session", takeLease, err)
	}
	takeAfter, err := svc.Store().GetPlacement(ctx, tenant, takeover)
	if err != nil || takeAfter.WorkerID != "w-takeover" || takeAfter.Epoch != takeBefore.Epoch+1 ||
		!takeAfter.LeaseUntil.After(takeBefore.LeaseUntil) {
		t.Fatalf("takeover placement = %+v before=%+v err=%v, want adopted epoch+1", takeAfter, takeBefore, err)
	}

	// Missing placement: claim blocks to placement_unavailable and the sweeper
	// refuses to promote it (no promote/block livelock) until placement returns.
	missing := newSession()
	prepareCommit(missing, "p0-missing")
	if _, err := svc.Leave(ctx, placement.LeaveRequest{
		TenantID: tenant, SessionID: missing, WorkerID: "w-owner", ExpectedEpoch: 1,
	}); err != nil {
		t.Fatalf("leave missing placement: %v", err)
	}
	if _, err := kern.Claim(ctx, "w-owner", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim without placement = %v, want ErrNoRunnable", err)
	}
	if status, _ := sqliteWiringRunFact(t, st, tenant, missing); status != "queued" {
		t.Fatalf("missing-placement run status = %q, want queued/placement_unavailable", status)
	}
	if promoted, err := rt.Gate.SweepQueues(ctx); err != nil || len(promoted) != 0 {
		t.Fatalf("sweep without placement = %+v err=%v, want none promoted", promoted, err)
	}
	if status, _ := sqliteWiringRunFact(t, st, tenant, missing); status != "queued" {
		t.Fatalf("missing-placement run after sweep = %q, want still queued", status)
	}
	if err := rt.Gate.Prepare(ctx, tenant, missing); err != nil {
		t.Fatalf("re-prepare missing placement: %v", err)
	}
	promoted, err := rt.Gate.SweepQueues(ctx)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != missing {
		var status, reason, block, grp, seq string
		_ = st.TenantQuery(ctx, tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
			return r.QueryRow(ctx,
				`SELECT status, COALESCE(queue_reason,''), COALESCE(queue_block_reason,''),
				        COALESCE(group_id,''), COALESCE(CAST(queue_seq AS TEXT),'')
				   FROM runs WHERE tenant_id = ?1 AND session_id = ?2
				  ORDER BY updated_at DESC LIMIT 1`,
				tenant.String(), missing.String()).Scan(&status, &reason, &block, &grp, &seq)
		})
		pl, perr := svc.Store().GetPlacement(ctx, tenant, missing)
		t.Fatalf("sweep after re-prepare = %+v err=%v run=%s/%s/%s/%s/%s placement=%+v perr=%v",
			promoted, err, status, reason, block, grp, seq, pl, perr)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: missing}, "w-owner", time.Minute); err != nil {
		t.Fatalf("claim after re-prepare/promotion: %v", err)
	}
}
