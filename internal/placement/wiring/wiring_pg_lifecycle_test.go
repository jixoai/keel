package wiring

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/store"
)

func openPGWiringTestStore(t *testing.T) *store.Store {
	t.Helper()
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
	return st
}

func pgWiringNewTenantSession(t *testing.T, st *store.Store, prefix string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, prefix+"-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return tenant, session
}

func pgWiringExpirePlacement(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	if _, err := st.ControlDB().Exec(context.Background(),
		`UPDATE session_placement SET lease_until = now() - interval '1 second'
		  WHERE tenant_id = $1 AND session_id = $2`, tenant, session); err != nil {
		t.Fatalf("expire placement: %v", err)
	}
}

func pgWiringMakeOldestHeadRun(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	if _, err := st.ControlDB().Exec(context.Background(),
		`UPDATE runs SET updated_at = '1970-01-01T00:00:00Z'
		  WHERE tenant_id = $1 AND run_id = (SELECT s.head_run_id FROM sessions s
		                                      WHERE s.tenant_id = $1 AND s.session_id = $2)`,
		tenant, session); err != nil {
		t.Fatalf("age head run for global claim ordering: %v", err)
	}
}

func pgWiringRunFact(t *testing.T, st *store.Store, tenant, session uuid.UUID) (string, int64) {
	t.Helper()
	var (
		status string
		memory int64
	)
	if err := st.ControlDB().QueryRow(context.Background(),
		`SELECT r.status, r.memory_bytes FROM sessions s
		   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
		  WHERE s.tenant_id = $1 AND s.session_id = $2`,
		tenant, session).Scan(&status, &memory); err != nil {
		t.Fatalf("read head run fact: %v", err)
	}
	return status, memory
}

// TestPGWiringBoundedGroupClaimPersistsEstimator is P1-3 on PostgreSQL: the
// input Run starts with memory_bytes=0; claim admission resolves the estimator
// propagated by wiring.New, admits it in the memory-bounded group and persists
// the estimate on the Run row.
func TestPGWiringBoundedGroupClaimPersistsEstimator(t *testing.T) {
	ctx := context.Background()
	st := openPGWiringTestStore(t)
	log, err := kernel.NewPG(ctx, st.ControlDB(), kernel.WithPlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new PG kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	rt, err := New(Config{
		Store:                    st,
		Kernel:                   kern,
		WorkerID:                 "pg-mem",
		DefaultMaxConcurrentRuns: 1,
		DefaultMemoryLimitBytes:  100,
		MemoryEstimator:          StaticMemoryEstimator(40),
	})
	if err != nil {
		t.Fatalf("wiring over PostgreSQL: %v", err)
	}
	tenant, session := pgWiringNewTenantSession(t, st, "pg-mem")
	if err := rt.Gate.Prepare(ctx, tenant, session); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	receipt, err := rt.Edge.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: tenant, SessionID: session},
		Kind:       kernel.KindUserMessage,
		RequestID:  "pg-mem-input",
		Payload:    []byte(`{"text":"bounded"}`),
		NativeEdge: true,
	})
	if err != nil {
		t.Fatalf("commit input: %v", err)
	}
	if status, memory := pgWiringRunFact(t, st, tenant, session); status != "pending" || memory != 0 {
		t.Fatalf("input run before claim = status %q memory %d, want pending/0", status, memory)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: session}, "pg-mem", time.Minute); err != nil {
		t.Fatalf("claim bounded input run: %v", err)
	}
	if status, memory := pgWiringRunFact(t, st, tenant, session); status != "running" || memory != 40 {
		t.Fatalf("claimed run = status %q memory %d, want running/40", status, memory)
	}
	if receipt.Seq == 0 {
		t.Fatalf("commit receipt seq = %d, want nonzero", receipt.Seq)
	}
}

// TestPGWiringPlacementLeaseRefreshAdoptionAndNonOwnerFilter is P0-1 on
// PostgreSQL: non-owner global claims leave a live placement's Run pending,
// owner claims refresh the lease, expired placements are adopted atomically by
// one or another worker, and missing placements neither bounce nor promote
// until the placement is re-established.
func TestPGWiringPlacementLeaseRefreshAdoptionAndNonOwnerFilter(t *testing.T) {
	ctx := context.Background()
	st := openPGWiringTestStore(t)
	log, err := kernel.NewPG(ctx, st.ControlDB(), kernel.WithPlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new PG kernel log: %v", err)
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
		t.Fatalf("wiring over PostgreSQL: %v", err)
	}
	svc := rt.Gate.Service()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "pg-p0-"+tenant.String()[:8]); err != nil {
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

	// Live non-owner holder: global scan by another worker does not touch it.
	// The shared test database may hold unrelated pending Runs; make this Run
	// the globally oldest candidate so a missing placement filter would pick it.
	live := newSession()
	prepareCommit(live, "pg-p0-live")
	pgWiringMakeOldestHeadRun(t, st, tenant, live)
	otherLease, otherErr := kern.Claim(ctx, "w-other", time.Minute)
	switch {
	case otherErr == nil:
		if otherLease.Scope.SessionID == live {
			t.Fatalf("non-owner global claim claimed the live-held run: %+v", otherLease)
		}
		if err := kern.Release(ctx, otherLease); err != nil {
			t.Fatalf("release unrelated shared-db run: %v", err)
		}
	case !errors.Is(otherErr, kernel.ErrNoRunnable):
		t.Fatalf("non-owner global claim = %v, want ErrNoRunnable", otherErr)
	}
	if status, _ := pgWiringRunFact(t, st, tenant, live); status != "pending" {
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

	// Single worker after TTL expiry adopts its own expired placement.
	single := newSession()
	prepareCommit(single, "pg-p0-single")
	singleBefore, err := svc.Store().GetPlacement(ctx, tenant, single)
	if err != nil {
		t.Fatalf("read single placement: %v", err)
	}
	pgWiringExpirePlacement(t, st, tenant, single)
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: single}, "w-owner", time.Minute); err != nil {
		t.Fatalf("single worker post-TTL claim: %v", err)
	}
	singleAfter, err := svc.Store().GetPlacement(ctx, tenant, single)
	if err != nil || singleAfter.WorkerID != "w-owner" || singleAfter.Epoch != singleBefore.Epoch+1 ||
		!singleAfter.LeaseUntil.After(singleBefore.LeaseUntil) {
		t.Fatalf("single post-TTL placement = %+v before=%+v err=%v, want adopted epoch+1", singleAfter, singleBefore, err)
	}

	// Another worker after TTL expiry takes over the expired placement.
	takeover := newSession()
	prepareCommit(takeover, "pg-p0-takeover")
	pgWiringMakeOldestHeadRun(t, st, tenant, takeover)
	takeBefore, err := svc.Store().GetPlacement(ctx, tenant, takeover)
	if err != nil {
		t.Fatalf("read takeover placement: %v", err)
	}
	pgWiringExpirePlacement(t, st, tenant, takeover)
	takeLease, err := kern.Claim(ctx, "w-takeover", time.Minute)
	if err != nil || takeLease.Scope.SessionID != takeover {
		t.Fatalf("takeover global claim = %+v err=%v, want expired session", takeLease, err)
	}
	takeAfter, err := svc.Store().GetPlacement(ctx, tenant, takeover)
	if err != nil || takeAfter.WorkerID != "w-takeover" || takeAfter.Epoch != takeBefore.Epoch+1 ||
		!takeAfter.LeaseUntil.After(takeBefore.LeaseUntil) {
		t.Fatalf("takeover placement = %+v before=%+v err=%v, want adopted epoch+1", takeAfter, takeBefore, err)
	}

	// Missing placement: block into placement_unavailable, sweeper refuses it,
	// then re-prepare + sweep/claim converge.
	missing := newSession()
	prepareCommit(missing, "pg-p0-missing")
	if _, err := svc.Leave(ctx, placement.LeaveRequest{
		TenantID: tenant, SessionID: missing, WorkerID: "w-owner", ExpectedEpoch: 1,
	}); err != nil {
		t.Fatalf("leave missing placement: %v", err)
	}
	pgWiringMakeOldestHeadRun(t, st, tenant, missing)
	if _, err := kern.Claim(ctx, "w-owner", time.Minute); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim without placement = %v, want ErrNoRunnable", err)
	}
	if status, _ := pgWiringRunFact(t, st, tenant, missing); status != "queued" {
		t.Fatalf("missing-placement run status = %q, want queued/placement_unavailable", status)
	}
	if promoted, err := svc.PromoteQueued(ctx, tenant); err != nil || len(promoted) != 0 {
		t.Fatalf("sweep without placement = %+v err=%v, want none promoted", promoted, err)
	}
	if status, _ := pgWiringRunFact(t, st, tenant, missing); status != "queued" {
		t.Fatalf("missing-placement run after sweep = %q, want still queued", status)
	}
	if err := rt.Gate.Prepare(ctx, tenant, missing); err != nil {
		t.Fatalf("re-prepare missing placement: %v", err)
	}
	promoted, err := svc.PromoteQueued(ctx, tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != missing {
		t.Fatalf("sweep after re-prepare = %+v err=%v, want missing session promoted", promoted, err)
	}
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: missing}, "w-owner", time.Minute); err != nil {
		t.Fatalf("claim after re-prepare/promotion: %v", err)
	}
}
