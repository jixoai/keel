package placement

// SQLite placement behavior. These tests exercise the same promises as the
// PostgreSQL suite (epoch fencing, counted admission, durable FIFO queue,
// group and tenant limits, promotion on release, ETA from observed durations)
// against a real lite store: one control database plus one file per tenant,
// with the per-file write coordinator as the serialization point.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	keelstore "github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

func sqlitePlacementPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "control.db")
}

func openSQLitePlacementStore(t *testing.T, path string) *keelstore.Store {
	t.Helper()
	st, err := keelstore.Open(context.Background(), keelstore.Config{
		Backend: keelstore.BackendSQLite,
		DSN:     "sqlite:" + path,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func sqliteTenant(t *testing.T, st *keelstore.Store) uuid.UUID {
	t.Helper()
	tenant := uuid.New()
	if err := st.CreateTenant(context.Background(), tenant, "placement-lite-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	return tenant
}

func sqliteSession(t *testing.T, st *keelstore.Store, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	session := uuid.New()
	if err := st.CreateSession(context.Background(), tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func sqliteService(t *testing.T, st *keelstore.Store, tenantLimit int) *Service {
	t.Helper()
	svc, err := New(Options{
		Store: NewSQLiteStore(st),
		TenantRunLimit: func(context.Context, uuid.UUID) (int, error) {
			return tenantLimit, nil
		},
	})
	if err != nil {
		t.Fatalf("new sqlite service: %v", err)
	}
	return svc
}

func sqliteMemoryService(t *testing.T, st *keelstore.Store, estimator MemoryEstimator) *Service {
	t.Helper()
	svc, err := New(Options{Store: NewSQLiteStore(st), MemoryEstimator: estimator})
	if err != nil {
		t.Fatalf("new sqlite memory service: %v", err)
	}
	return svc
}

func sqliteTenantQuery(t *testing.T, st *keelstore.Store, tenant uuid.UUID, fn func(storage.Queryer, storage.RowQueryer) error) {
	t.Helper()
	if err := st.TenantQuery(context.Background(), tenant, fn); err != nil {
		t.Fatalf("tenant query: %v", err)
	}
}

func sqliteTenantExec(t *testing.T, st *keelstore.Store, tenant uuid.UUID, sqlText string, args ...any) {
	t.Helper()
	err := st.TenantTransaction(context.Background(), tenant, func(tx storage.Tx) error {
		_, err := tx.Exec(context.Background(), sqlText, args...)
		return err
	})
	if err != nil {
		t.Fatalf("tenant exec: %v", err)
	}
}

func sqliteRunStatus(t *testing.T, st *keelstore.Store, tenant, session uuid.UUID) string {
	t.Helper()
	var status string
	sqliteTenantQuery(t, st, tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
		return r.QueryRow(context.Background(),
			`SELECT status FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), session.String()).Scan(&status)
	})
	return status
}

func sqliteCount(t *testing.T, st *keelstore.Store, tenant uuid.UUID, query string, args ...any) int {
	t.Helper()
	var n int
	sqliteTenantQuery(t, st, tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
		return r.QueryRow(context.Background(), query, args...).Scan(&n)
	})
	return n
}

// TestSQLiteClaimEpochAndLiveLease pins the same epoch CAS, holder-only renewal
// and post-expiry takeover the PostgreSQL store promises, now inside one
// tenant file transaction.
func TestSQLiteClaimEpochAndLiveLease(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-cas", 0)
	session := uuid.New()

	first := mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	if first.Epoch != 1 {
		t.Fatalf("first epoch = %d, want 1", first.Epoch)
	}
	_, err := svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: session,
		GroupID: &group.GroupID, WorkerID: "w2", ExpectedEpoch: 0})
	if conflict := asConflict(t, err); conflict.Reason != ReasonEpochMismatch || conflict.CurrentEpoch != 1 {
		t.Fatalf("claim expected 0 = %+v, want epoch_mismatch current 1", conflict)
	}
	_, err = svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: session,
		GroupID: &group.GroupID, WorkerID: "w2", ExpectedEpoch: 1})
	if conflict := asConflict(t, err); conflict.Reason != ReasonLeaseHeld || conflict.Holder != "w1" {
		t.Fatalf("live lease takeover = %+v, want lease_held by w1", conflict)
	}
	renewed, err := svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: session,
		GroupID: &group.GroupID, WorkerID: "w1", ExpectedEpoch: 1, TTL: time.Minute})
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed.Epoch != 2 {
		t.Fatalf("renewed epoch = %d, want 2", renewed.Epoch)
	}
	_, err = svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: session,
		GroupID: &group.GroupID, WorkerID: "w1", ExpectedEpoch: 1})
	if conflict := asConflict(t, err); conflict.Reason != ReasonEpochMismatch || conflict.CurrentEpoch != 2 {
		t.Fatalf("stale claim = %+v, want epoch_mismatch current 2", conflict)
	}

	expiring := uuid.New()
	mustJoin(t, svc, tenant, expiring, group.GroupID, "w1", 120*time.Millisecond)
	time.Sleep(250 * time.Millisecond)
	taken, err := svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: expiring,
		GroupID: &group.GroupID, WorkerID: "w2", ExpectedEpoch: 1})
	if err != nil {
		t.Fatalf("expired takeover: %v", err)
	}
	if taken.WorkerID != "w2" || taken.Epoch != 2 {
		t.Fatalf("expired takeover = %+v, want w2 epoch 2", taken)
	}

	leaving := uuid.New()
	left := mustJoin(t, svc, tenant, leaving, group.GroupID, "w1", time.Minute)
	if _, err := svc.Leave(ctx, LeaveRequest{TenantID: tenant, SessionID: leaving,
		WorkerID: "w2", ExpectedEpoch: left.Epoch}); !IsConflict(err) {
		t.Fatalf("leave by non-holder = %v, want conflict", err)
	}
	if _, err := svc.Leave(ctx, LeaveRequest{TenantID: tenant, SessionID: leaving,
		WorkerID: "w1", ExpectedEpoch: left.Epoch}); err != nil {
		t.Fatalf("leave: %v", err)
	}
	if _, err := svc.Store().GetPlacement(ctx, tenant, leaving); !errors.Is(err, ErrPlacementNotFound) {
		t.Fatalf("placement still present after leave: %v", err)
	}
}

// TestSQLiteQueueFIFOAndPromotionOnRelease pins the durable FIFO order and the
// guarded promotion: the head becomes pending, the next one moves to position
// 1, and a repeated sweep promotes nothing.
func TestSQLiteQueueFIFOAndPromotionOnRelease(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-queue-fifo", 1)
	holder, second, third := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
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

	if err := svc.ReleaseRun(ctx, tenant, holder); err != nil {
		t.Fatalf("release holder: %v", err)
	}
	if status := sqliteRunStatus(t, st, tenant, holder); status != RunStatusDone {
		t.Fatalf("holder after release = %q, want done", status)
	}
	if status := sqliteRunStatus(t, st, tenant, second); status != RunStatusPending {
		t.Fatalf("second after release = %q, want pending (promoted)", status)
	}
	state, err := svc.QueueState(ctx, tenant, third)
	if err != nil || !state.Queued || state.Position != 1 {
		t.Fatalf("third queue state = %+v err=%v, want queued at position 1", state, err)
	}
	promoted, err := svc.PromoteQueued(ctx, tenant)
	if err != nil || len(promoted) != 0 {
		t.Fatalf("second promotion = %+v err=%v, want none", promoted, err)
	}
}

// TestSQLiteQueuedReAdmissionCannotJumpTheQueue is the FIFO fairness guard: a
// repeated input for a later queued run promotes the earlier head instead.
func TestSQLiteQueuedReAdmissionCannotJumpTheQueue(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-no-jump", 1)
	holder, first, second := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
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
	sqliteTenantExec(t, st, tenant,
		`UPDATE runs SET status = 'done', queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), holder.String())
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: second})
	if err != nil {
		t.Fatalf("re-admit second: %v", err)
	}
	if !admission.Queued || admission.QueuePosition != 1 {
		t.Fatalf("re-admitted second = %+v, want still queued at position 1", admission)
	}
	if status := sqliteRunStatus(t, st, tenant, first); status != RunStatusPending {
		t.Fatalf("first after re-admission = %q, want pending (the head keeps FIFO)", status)
	}
}

// TestSQLiteTenantQuotaIsAHardRefusal pins the tenant quota boundary: the
// second run is a typed 429 and writes no queued row.
func TestSQLiteTenantQuotaIsAHardRefusal(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 1)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-quota", 2)
	first, second := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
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
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2 AND status = 'queued'`,
		tenant, second); n != 0 {
		t.Fatalf("tenant quota refusal wrote %d queued rows, want 0", n)
	}
}

// TestSQLiteGroupLimitAndMemoryCeiling pins the group slot and memory limits:
// a full group queues, a memory refusal writes no row, and an unknown estimate
// is the typed unsupported failure.
func TestSQLiteGroupLimitAndMemoryCeiling(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	estimates := map[uuid.UUID]int64{}
	svc := sqliteMemoryService(t, st, estimator(estimates))
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := memoryGroup(t, svc, tenant, "lite-limits", 2, 100)
	a, b, c := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
	estimates[a], estimates[b], estimates[c] = 60, 50, 30
	for _, session := range []uuid.UUID{a, b, c} {
		mustJoin(t, svc, tenant, session, group.GroupID, "w1", time.Minute)
	}
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: a}); err != nil || admission.Queued {
		t.Fatalf("admit a = %+v err=%v", admission, err)
	}
	// Memory is a hard ceiling: 60 + 50 > 100, so b is refused, not queued.
	_, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: b})
	var capacity *CapacityError
	if !errors.As(err, &capacity) || capacity.Reason != CapacityGroupMemory {
		t.Fatalf("memory refusal = %v, want group_memory_full", err)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2`, tenant, b); n != 0 {
		t.Fatalf("memory refusal wrote %d run rows, want 0", n)
	}
	// c fits (60 + 30 <= 100) and is admitted; the group is now full.
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: c}); err != nil || admission.Queued {
		t.Fatalf("admit c = %+v err=%v", admission, err)
	}
	// A bounded group without an estimate is unsupported, never a zero.
	unknown := sqliteSession(t, st, tenant)
	mustJoin(t, svc, tenant, unknown, group.GroupID, "w1", time.Minute)
	_, err = svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: unknown})
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) || unsupported.Reason != ReasonMemoryEstimateUnavailable {
		t.Fatalf("unknown estimate = %v, want the typed unsupported failure", err)
	}
}

// TestSQLiteQueueETAFromObservedDurations pins the ETA windows: group samples
// win, a group without samples falls back to the tenant window, and the newest
// ETASampleWindow samples are retained.
func TestSQLiteQueueETAFromObservedDurations(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "lite-eta-a", 1)
	holder, waiting := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
	for _, session := range []uuid.UUID{holder, waiting} {
		mustJoin(t, svc, tenant, session, groupA.GroupID, "w1", time.Minute)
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

	// A second group has no samples of its own; the tenant window is the
	// documented fallback.
	groupB := mustGroup(t, svc, tenant, "lite-eta-b", 1)
	holderB, waitingB := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
	for _, session := range []uuid.UUID{holderB, waitingB} {
		mustJoin(t, svc, tenant, session, groupB.GroupID, "w1", time.Minute)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holderB}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waitingB}); err != nil {
		t.Fatal(err)
	}
	tenantState, err := svc.QueueState(ctx, tenant, waitingB)
	if err != nil {
		t.Fatal(err)
	}
	if !tenantState.ETA.Known || tenantState.ETA.Basis != "tenant" || tenantState.ETA.Wait != 4*time.Second {
		t.Fatalf("tenant ETA = %+v, want known 4s from the tenant window", tenantState.ETA)
	}

	// Samples are pruned to the retention bound.
	for i := 0; i < ETASampleRetention+10; i++ {
		if err := svc.ObserveRunDuration(ctx, tenant, holder, time.Duration(i+1)*time.Second); err != nil {
			t.Fatalf("observe duration: %v", err)
		}
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM run_duration_samples WHERE tenant_id = ?1 AND group_id = ?2`,
		tenant, groupA.GroupID); n > ETASampleRetention {
		t.Fatalf("retained samples = %d, want <= %d", n, ETASampleRetention)
	}
}

// TestSQLiteRestartDurability proves the lite store survives a process
// restart: groups, placements, the queued row and its FIFO position are read
// back from the files, and promotion after restart behaves like in-process.
func TestSQLiteRestartDurability(t *testing.T) {
	path := sqlitePlacementPath(t)
	ctx := context.Background()
	st := openSQLitePlacementStore(t, path)
	svc := sqliteService(t, st, 0)
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-restart", 1)
	holder, waiting := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
	placed := mustJoin(t, svc, tenant, holder, group.GroupID, "w1", time.Minute)
	mustJoin(t, svc, tenant, waiting, group.GroupID, "w1", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holder}); err != nil {
		t.Fatal(err)
	}
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting}); err != nil || !admission.Queued {
		t.Fatalf("queue waiting = %+v err=%v", admission, err)
	}
	if err := svc.ObserveRunDuration(ctx, tenant, holder, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	st.Close()

	reopened := openSQLitePlacementStore(t, path)
	svc = sqliteService(t, reopened, 0)
	gotGroup, err := svc.GetGroup(ctx, tenant, group.GroupID)
	if err != nil || gotGroup.Name != "lite-restart" || gotGroup.MaxConcurrentRuns != 1 {
		t.Fatalf("group after restart = %+v err=%v", gotGroup, err)
	}
	gotPlacement, err := svc.Store().GetPlacement(ctx, tenant, holder)
	if err != nil || gotPlacement.Epoch != placed.Epoch || gotPlacement.WorkerID != "w1" {
		t.Fatalf("placement after restart = %+v err=%v", gotPlacement, err)
	}
	state, err := svc.QueueState(ctx, tenant, waiting)
	if err != nil || !state.Queued || state.Position != 1 {
		t.Fatalf("queue state after restart = %+v err=%v, want queued at 1", state, err)
	}
	if !state.ETA.Known || state.ETA.Wait != 3*time.Second {
		t.Fatalf("ETA after restart = %+v, want the persisted 3s sample", state.ETA)
	}

	// The queue converges after the restart without an in-process settlement.
	if err := svc.ReleaseRun(ctx, tenant, holder); err != nil {
		t.Fatalf("release after restart: %v", err)
	}
	if status := sqliteRunStatus(t, reopened, tenant, waiting); status != RunStatusPending {
		t.Fatalf("waiting after restart promotion = %q, want pending", status)
	}
}

// TestSQLiteCrossTenantIsolation proves the file boundary: two tenants can use
// the same group id, group name and even session id without seeing each other's
// groups, placements, queue positions or usage.
func TestSQLiteCrossTenantIsolation(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenantA, tenantB := sqliteTenant(t, st), sqliteTenant(t, st)
	sharedGroup := uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	for _, scope := range []struct {
		tenant, session uuid.UUID
		worker          string
	}{{tenantA, sessionA, "worker-a"}, {tenantB, sessionB, "worker-b"}} {
		if err := st.CreateSession(ctx, scope.tenant, scope.session); err != nil {
			t.Fatalf("create session: %v", err)
		}
		if _, err := svc.CreateGroup(ctx, GroupSpec{
			TenantID: scope.tenant, GroupID: sharedGroup, Name: "shared-group", MaxConcurrentRuns: 1,
		}); err != nil {
			t.Fatalf("create shared group: %v", err)
		}
		if _, err := svc.Join(ctx, JoinRequest{
			TenantID: scope.tenant, SessionID: scope.session,
			GroupID: &sharedGroup, WorkerID: scope.worker, TTL: time.Minute,
		}); err != nil {
			t.Fatalf("join: %v", err)
		}
		if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: scope.tenant, SessionID: scope.session}); err != nil {
			t.Fatalf("admit: %v", err)
		}
	}
	// Each side sees exactly its own placement, group list and usage, despite
	// the identical group id and name.
	for _, scope := range []struct {
		tenant, session uuid.UUID
		worker          string
	}{{tenantA, sessionA, "worker-a"}, {tenantB, sessionB, "worker-b"}} {
		placed, err := svc.Store().GetPlacement(ctx, scope.tenant, scope.session)
		if err != nil || placed.WorkerID != scope.worker || placed.SessionID != scope.session {
			t.Fatalf("placement for %s = %+v err=%v", scope.worker, placed, err)
		}
		groups, err := svc.ListGroups(ctx, scope.tenant)
		if err != nil || len(groups) != 1 || groups[0].GroupID != sharedGroup {
			t.Fatalf("groups for %s = %+v err=%v", scope.worker, groups, err)
		}
		usage, err := svc.Store().GroupUsage(ctx, scope.tenant)
		if err != nil || usage[sharedGroup].Runs != 1 {
			t.Fatalf("usage for %s = %+v err=%v", scope.worker, usage, err)
		}
	}
	// A foreign session is not visible through the other tenant's store.
	if _, err := svc.Store().GetPlacement(ctx, tenantA, sessionB); !errors.Is(err, ErrPlacementNotFound) {
		t.Fatalf("tenant A read tenant B's placement: %v", err)
	}
	if _, err := svc.Store().GetPlacement(ctx, tenantB, sessionA); !errors.Is(err, ErrPlacementNotFound) {
		t.Fatalf("tenant B read tenant A's placement: %v", err)
	}
	// A queued row in one tenant is the only tenant the recovery sweep names.
	tenantC := sqliteTenant(t, st)
	if _, err := svc.CreateGroup(ctx, GroupSpec{
		TenantID: tenantC, GroupID: sharedGroup, Name: "shared-group", MaxConcurrentRuns: 1,
	}); err != nil {
		t.Fatalf("create group c: %v", err)
	}
	sessionC := sqliteSession(t, st, tenantC)
	mustJoin(t, svc, tenantC, sessionC, sharedGroup, "worker-c", time.Minute)
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenantC, SessionID: sessionC}); err != nil {
		t.Fatalf("admit c: %v", err)
	}
	queued := sqliteSession(t, st, tenantC)
	mustJoin(t, svc, tenantC, queued, sharedGroup, "worker-c", time.Minute)
	if admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenantC, SessionID: queued}); err != nil || !admission.Queued {
		t.Fatalf("queue c = %+v err=%v", admission, err)
	}
	tenants, err := svc.Store().QueuedTenants(ctx)
	if err != nil {
		t.Fatalf("queued tenants: %v", err)
	}
	if len(tenants) != 1 || tenants[0] != tenantC {
		t.Fatalf("queued tenants = %v, want [%s]", tenants, tenantC)
	}
}

// TestSQLiteConcurrentAdmissionsNoOversell runs concurrent admissions against
// one tenant file: the writer coordinator serializes them, exactly the group
// limit is admitted and every other run is durably queued (never refused).
func TestSQLiteConcurrentAdmissionsNoOversell(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-race", 3)
	const sessions = 20
	ids := make([]uuid.UUID, sessions)
	for i := range ids {
		ids[i] = sqliteSession(t, st, tenant)
		mustJoin(t, svc, tenant, ids[i], group.GroupID, "w1", time.Minute)
	}

	var admitted, queued, refused, untyped atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, sessions)
	for _, session := range ids {
		session := session
		wg.Add(1)
		go func() {
			defer wg.Done()
			admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session})
			switch {
			case err == nil && admission.Queued:
				queued.Add(1)
			case err == nil:
				admitted.Add(1)
			case IsCapacity(err):
				refused.Add(1)
			default:
				untyped.Add(1)
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("untyped admission error: %v", err)
	}
	if admitted.Load() != 3 || queued.Load() != 17 || refused.Load() != 0 || untyped.Load() != 0 {
		t.Fatalf("race admitted=%d queued=%d refused=%d untyped=%d, want 3/17/0/0",
			admitted.Load(), queued.Load(), refused.Load(), untyped.Load())
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND group_id = ?2
		   AND status IN ('pending', 'running')`, tenant, group.GroupID); n != 3 {
		t.Fatalf("active group runs = %d, want 3", n)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND group_id = ?2 AND status = 'queued'`,
		tenant, group.GroupID); n != 17 {
		t.Fatalf("queued runs = %d, want 17", n)
	}
}

// TestSQLiteDrainingGroup pins drain semantics on the lite store: an existing
// placement may renew, but no new session is placed and no run is admitted.
func TestSQLiteDrainingGroup(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-drain", 0)
	existing := sqliteSession(t, st, tenant)
	placed := mustJoin(t, svc, tenant, existing, group.GroupID, "w1", time.Minute)

	if _, err := svc.SetGroupStatus(ctx, tenant, group.GroupID, StatusDraining); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if _, err := svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: existing,
		GroupID: &group.GroupID, WorkerID: "w1", ExpectedEpoch: placed.Epoch}); err != nil {
		t.Fatalf("renewal in draining group: %v", err)
	}
	_, err := svc.Join(ctx, JoinRequest{TenantID: tenant, SessionID: uuid.New(),
		GroupID: &group.GroupID, WorkerID: "w2"})
	if conflict := asConflict(t, err); conflict.Reason != ReasonGroupDraining {
		t.Fatalf("new placement in draining group = %+v, want group_draining", conflict)
	}
	if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: existing}); err == nil {
		t.Fatal("run admitted into a draining group")
	}
	if _, err := svc.SetGroupStatus(ctx, tenant, group.GroupID, StatusRetired); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := svc.SetGroupStatus(ctx, tenant, group.GroupID, StatusActive); err == nil {
		t.Fatal("retired group was reactivated")
	}
}

// TestSQLiteQueuedRunFollowsAPlacementMove pins the re-home path: a queued row
// follows its placement to the new group at that group's queue tail and is
// admitted there when capacity allows.
func TestSQLiteQueuedRunFollowsAPlacementMove(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "lite-move-a", 1)
	groupB := mustGroup(t, svc, tenant, "lite-move-b", 1)
	holder, moving := sqliteSession(t, st, tenant), sqliteSession(t, st, tenant)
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
	if status := sqliteRunStatus(t, st, tenant, moving); status != RunStatusPending {
		t.Fatalf("moved run status = %q, want pending", status)
	}
	var storedGroup string
	sqliteTenantQuery(t, st, tenant, func(_ storage.Queryer, r storage.RowQueryer) error {
		return r.QueryRow(ctx,
			`SELECT group_id FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), moving.String()).Scan(&storedGroup)
	})
	if storedGroup != groupB.GroupID.String() {
		t.Fatalf("moved run group = %s, want %s", storedGroup, groupB.GroupID)
	}
}

// TestSQLiteUnwiredStoreFailsClosed pins the constructor boundary: a store
// with no tenant surface is a typed unsupported error, never a panic.
func TestSQLiteUnwiredStoreFailsClosed(t *testing.T) {
	store := NewSQLiteStore(nil)
	_, err := store.ListGroups(context.Background(), uuid.New())
	if !errors.Is(err, keelstore.ErrUnsupported) {
		t.Fatalf("unwired list = %v, want ErrUnsupported chain", err)
	}
	_, err = store.QueuedTenants(context.Background())
	if err == nil || !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("unwired queued tenants = %v, want storage.ErrUnsupported", err)
	}
}

// TestSQLitePlacementTablesAreTenantScoped guards the tenant boundary from both
// sides: the database guard refuses a write whose row tenant differs from the
// file's pin, and the placement reads still filter the routing tenant. The file
// boundary remains the primary isolation; this pins the second line.
func TestSQLitePlacementTablesAreTenantScoped(t *testing.T) {
	path := sqlitePlacementPath(t)
	st := openSQLitePlacementStore(t, path)
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-scoped", 1)
	other := uuid.New()
	mislabeledGroup := uuid.New()
	err := st.TenantTransaction(ctx, tenant, func(tx storage.Tx) error {
		_, execErr := tx.Exec(ctx,
			`INSERT INTO groups (tenant_id, group_id, name) VALUES (?1, ?2, 'mislabeled')`,
			other.String(), mislabeledGroup.String())
		return execErr
	})
	if err == nil || !strings.Contains(err.Error(), "tenant guard") {
		t.Fatalf("mislabeled tenant write = %v, want the tenant-guard refusal", err)
	}
	// The guard makes a mislabeled row impossible through the store. Drop the
	// guard trigger on a raw file connection to plant one anyway, then prove
	// the placement reads still filter by the routing tenant.
	raw, err := sql.Open("sqlite", filepath.Join(path+".tenants", tenant.String()+".db"))
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `DROP TRIGGER IF EXISTS "keel_guard_groups_insert"`); err != nil {
		raw.Close()
		t.Fatalf("drop guard trigger: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO groups (tenant_id, group_id, name) VALUES (?1, ?2, 'mislabeled')`,
		other.String(), mislabeledGroup.String()); err != nil {
		raw.Close()
		t.Fatalf("insert mislabeled row: %v", err)
	}
	raw.Close()
	groups, err := svc.ListGroups(ctx, tenant)
	if err != nil {
		t.Fatalf("list groups: %v", err)
	}
	for _, got := range groups {
		if got.TenantID != tenant {
			t.Fatalf("list groups leaked a row for tenant %s: %+v", got.TenantID, got)
		}
	}
	if len(groups) != 1 || groups[0].GroupID != group.GroupID {
		t.Fatalf("groups = %+v, want only %s", groups, group.GroupID)
	}
	if _, err := svc.GetGroup(ctx, tenant, mislabeledGroup); !errors.Is(err, ErrGroupNotFound) {
		t.Fatalf("tenant predicate did not hide the mislabeled group: %v", err)
	}
}

// TestSQLiteConcurrentClaimsSingleWinner pins the epoch CAS under concurrency:
// many workers race for one session in two groups, exactly one claim wins, and
// every loser is a typed conflict (never an untyped storage error or a second
// placement row).
func TestSQLiteConcurrentClaimsSingleWinner(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "lite-race-claim-a", 0)
	groupB := mustGroup(t, svc, tenant, "lite-race-claim-b", 0)
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}

	const claims = 24
	var wins, conflicts atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, claims)
	for i := 0; i < claims; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			group := groupA.GroupID
			if i%2 == 1 {
				group = groupB.GroupID
			}
			_, err := svc.Claim(ctx, ClaimRequest{TenantID: tenant, SessionID: session,
				GroupID: &group, WorkerID: "w-" + uuid.NewString()})
			if err == nil {
				wins.Add(1)
				return
			}
			var conflict *Conflict
			if errors.As(err, &conflict) {
				conflicts.Add(1)
				return
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("untyped claim error: %v", err)
	}
	if wins.Load() != 1 || conflicts.Load() != claims-1 {
		t.Fatalf("claim race wins=%d conflicts=%d, want 1/%d", wins.Load(), conflicts.Load(), claims-1)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM session_placement WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session); n != 1 {
		t.Fatalf("placement rows = %d, want 1", n)
	}
	admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session})
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if admission.AlreadyActive || admission.ActiveTenant != 1 {
		t.Fatalf("first admission = %+v", admission)
	}
	again, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session})
	if err != nil || !again.AlreadyActive || again.ActiveTenant != 1 {
		t.Fatalf("second admission = %+v err=%v, want already-active", again, err)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session); n != 1 {
		t.Fatalf("run rows = %d, want 1", n)
	}
}

// TestSQLiteConcurrentReleaseAndPromotionPromoteEachHeadOnce frees four slots
// and races ReleaseRun/PromoteQueued: the guarded queued->pending write makes
// every queue head promote exactly once, so the final state is four pending,
// two queued, and no session appears twice in the promotion results.
func TestSQLiteConcurrentReleaseAndPromotionPromoteEachHeadOnce(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	svc := sqliteService(t, st, 0)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	group := mustGroup(t, svc, tenant, "lite-race-promote", 4)
	holders := make([]uuid.UUID, 4)
	waiting := make([]uuid.UUID, 6)
	for i := range holders {
		holders[i] = sqliteSession(t, st, tenant)
		mustJoin(t, svc, tenant, holders[i], group.GroupID, "w1", time.Minute)
		if _, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: holders[i]}); err != nil {
			t.Fatalf("admit holder %d: %v", i, err)
		}
	}
	for i := range waiting {
		waiting[i] = sqliteSession(t, st, tenant)
		mustJoin(t, svc, tenant, waiting[i], group.GroupID, "w1", time.Minute)
		admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: waiting[i]})
		if err != nil || !admission.Queued || admission.QueuePosition != i+1 {
			t.Fatalf("queue %d = %+v err=%v, want position %d", i, admission, err, i+1)
		}
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		promoted = map[uuid.UUID]int{}
		errs     = make(chan error, 64)
	)
	for _, session := range holders {
		session := session
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.ReleaseRun(ctx, tenant, session); err != nil {
				errs <- err
			}
		}()
	}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := svc.PromoteQueued(ctx, tenant)
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, promotion := range result {
				promoted[promotion.SessionID]++
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent release/promote: %v", err)
	}
	for session, count := range promoted {
		if count != 1 {
			t.Fatalf("session %s returned from promotion %d times, want exactly once", session, count)
		}
	}
	// FIFO: the four freed slots go to the first four waiters, and the tail
	// stays queued (a concurrent pass that promoted out of order would fail
	// here even if the total count happened to be right).
	for i, session := range waiting {
		status := sqliteRunStatus(t, st, tenant, session)
		if i < len(holders) {
			if status != RunStatusPending {
				t.Fatalf("waiting[%d] status = %q, want pending (the first %d heads)", i, status, len(holders))
			}
			continue
		}
		if status != RunStatusQueued {
			t.Fatalf("waiting[%d] status = %q, want still queued", i, status)
		}
		if state, err := svc.QueueState(ctx, tenant, session); err != nil || !state.Queued {
			t.Fatalf("queue state waiting[%d] = %+v err=%v, want queued", i, state, err)
		}
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND status IN ('pending','running')`,
		tenant); n != 4 {
		t.Fatalf("active runs = %d, want 4", n)
	}
}

// TestSQLiteConcurrentTwoGroupQuotaNoOversell races admissions across two groups
// under one tenant quota: exactly the quota is admitted, every loser is the
// typed tenant refusal, and no queued row can bypass the quota.
func TestSQLiteConcurrentTwoGroupQuotaNoOversell(t *testing.T) {
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	const limit = 3
	svc := sqliteService(t, st, limit)
	ctx := context.Background()
	tenant := sqliteTenant(t, st)
	groupA := mustGroup(t, svc, tenant, "lite-quota-race-a", 0)
	groupB := mustGroup(t, svc, tenant, "lite-quota-race-b", 0)
	const sessions = 20
	ids := make([]uuid.UUID, sessions)
	for i := range ids {
		ids[i] = sqliteSession(t, st, tenant)
		group := groupA.GroupID
		if i%2 == 1 {
			group = groupB.GroupID
		}
		mustJoin(t, svc, tenant, ids[i], group, "w1", time.Minute)
	}

	var admitted, refused, other atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, sessions)
	for _, session := range ids {
		session := session
		wg.Add(1)
		go func() {
			defer wg.Done()
			admission, err := svc.AdmitRun(ctx, AdmitRequest{TenantID: tenant, SessionID: session})
			switch {
			case err == nil && !admission.Queued:
				admitted.Add(1)
			case IsCapacity(err):
				var capacity *CapacityError
				if !errors.As(err, &capacity) || capacity.Reason != CapacityTenant {
					errs <- fmt.Errorf("capacity reason = %v, want tenant quota", err)
					return
				}
				refused.Add(1)
			case err == nil:
				errs <- fmt.Errorf("admission queued despite tenant quota: %+v", admission)
			default:
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("quota race: %v", err)
	}
	if admitted.Load() != limit || refused.Load() != sessions-limit || other.Load() != 0 {
		t.Fatalf("quota race admitted=%d refused=%d other=%d, want %d/%d/0",
			admitted.Load(), refused.Load(), other.Load(), limit, sessions-limit)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND status IN ('pending','running')`,
		tenant); n != limit {
		t.Fatalf("active runs = %d, want %d", n, limit)
	}
	if n := sqliteCount(t, st, tenant,
		`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND status = 'queued'`, tenant); n != 0 {
		t.Fatalf("queued runs = %d, want 0 (the quota is a hard refusal)", n)
	}
}
