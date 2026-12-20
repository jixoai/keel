package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// --- helpers --------------------------------------------------------------

// sqliteRunExec runs a test-only statement inside a scoped tenant write
// transaction; an unscoped tenant row write is rejected by the guard.
func sqliteRunExec(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := sqliteBackendOf(t, st).withTenantWrite(ctx, tenant, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx, statement, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
}

func sqliteRunInt(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) int64 {
	t.Helper()
	ctx := context.Background()
	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	var n int64
	if err := db.QueryRow(ctx, statement, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return n
}

func sqliteRunText(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	var s string
	if err := db.QueryRow(ctx, statement, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return s
}

func waitSQLiteLeaseExpiry(t *testing.T, st *Store, tenant, session uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		run, err := st.GetRun(context.Background(), tenant, session)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		if run.LeaseUntil != nil && !run.LeaseUntil.After(time.Now()) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("lease did not expire: %+v", run)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func expireSQLiteRunLease(t *testing.T, st *Store, tenant, session uuid.UUID) {
	t.Helper()
	sqliteRunExec(t, st, tenant,
		`UPDATE run_attempts SET lease_until = 1
		  WHERE tenant_id = ?1 AND status IN ('running', 'canceling')
		    AND run_id = (SELECT run_id FROM runs WHERE tenant_id = ?1 AND session_id = ?2)`,
		tenant.String(), session.String())
}

func mustSQLiteRun(t *testing.T, st *Store, tenant, session uuid.UUID) Run {
	t.Helper()
	run, err := st.GetRun(context.Background(), tenant, session)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	return run
}

// forceOldestSQLiteRun makes one row the globally oldest claim candidate so a
// test can claim a specific session while other pending rows exist. Each call
// uses a newer (more negative) timestamp, so it also wins ties against an
// earlier forced row that is still pending.
func forceOldestSQLiteRun(t *testing.T, st *Store, tenant, session uuid.UUID) {
	t.Helper()
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String(), -time.Now().UnixMicro())
}

func claimSQLiteRun(t *testing.T, st *Store, tenant, session uuid.UUID, lease time.Duration) Run {
	t.Helper()
	forceOldestSQLiteRun(t, st, tenant, session)
	run, err := st.ClaimRun(context.Background(), lease)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if run.TenantID != tenant || run.SessionID != session {
		t.Fatalf("claimed %s/%s, want %s/%s", run.TenantID, run.SessionID, tenant, session)
	}
	return run
}

// --- lifecycle ------------------------------------------------------------

func TestSQLiteRunEnqueueClaimRenewFinish(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-lifecycle.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	if _, err := st.GetRun(ctx, tenant, session); !errors.Is(err, ErrNoRun) {
		t.Fatalf("missing run = %v, want ErrNoRun", err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	run := mustSQLiteRun(t, st, tenant, session)
	if run.Status != RunPending || run.Attempts != 0 || run.CursorSeq != 0 || run.LeaseUntil != nil || run.LastError != "" {
		t.Fatalf("enqueued run = %+v", run)
	}
	// A repair enqueue of a pending row is a no-op.
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("repeat enqueue: %v", err)
	}
	if run := mustSQLiteRun(t, st, tenant, session); run.Status != RunPending || run.Attempts != 0 {
		t.Fatalf("repeat enqueue changed the row: %+v", run)
	}

	claimed, err := st.ClaimRun(ctx, 30*time.Second)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.TenantID != tenant || claimed.SessionID != session {
		t.Fatalf("claim returned another tenant's run: %+v", claimed)
	}
	if claimed.Status != RunRunning || claimed.Attempts != 1 || claimed.Reclaimed {
		t.Fatalf("claimed run = %+v", claimed)
	}
	if claimed.LeaseUntil == nil || !claimed.LeaseUntil.After(time.Now()) {
		t.Fatalf("claim did not set a live lease: %+v", claimed)
	}
	firstLease := *claimed.LeaseUntil
	// A live lease is not claimable.
	if _, err := st.ClaimRun(ctx, time.Second); !errors.Is(err, ErrNoRun) {
		t.Fatalf("claim with live lease = %v, want ErrNoRun", err)
	}

	if err := st.RenewLease(ctx, tenant, session, 2*time.Minute); err != nil {
		t.Fatalf("renew: %v", err)
	}
	renewed := mustSQLiteRun(t, st, tenant, session)
	if renewed.LeaseUntil == nil || !renewed.LeaseUntil.After(firstLease) {
		t.Fatalf("renew did not extend the lease: before=%s after=%v", firstLease, renewed.LeaseUntil)
	}
	// PG's RenewLease is a no-op (not an error) when no running row exists.
	if err := st.RenewLease(ctx, tenant, uuid.New(), time.Minute); err != nil {
		t.Fatalf("renew missing run: %v", err)
	}

	userSeq, err := st.AppendEvent(ctx, tenant, session, EventUserMessage, map[string]string{"text": "one"})
	if err != nil {
		t.Fatalf("append user message: %v", err)
	}
	status, err := st.FinishRun(ctx, tenant, session, userSeq, nil, 3, 1)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if status != RunDone {
		t.Fatalf("finish status = %q, want done", status)
	}
	done := mustSQLiteRun(t, st, tenant, session)
	if done.Status != RunDone || done.Attempts != 1 || done.CursorSeq != userSeq || done.LeaseUntil != nil || done.LastError != "" {
		t.Fatalf("finished run = %+v", done)
	}
	// A zombie attempt that still believes it owns attempt 1 must not move the
	// terminal row.
	_, staleErr := st.FinishRun(ctx, tenant, session, 0, errors.New("zombie"), 3, 1)
	if !errors.Is(staleErr, ErrStaleRun) {
		t.Fatalf("zombie finish = %v, want ErrStaleRun", staleErr)
	}
	if !strings.Contains(staleErr.Error(), "have status=done attempts=1, want running attempts=1") {
		t.Fatalf("stale error string = %q", staleErr.Error())
	}
	if run := mustSQLiteRun(t, st, tenant, session); run.Status != RunDone || run.LastError != "" {
		t.Fatalf("zombie overwrote the row: %+v", run)
	}

	// A finish of a row that never existed is the same stale contract.
	if _, err := st.FinishRun(ctx, tenant, uuid.New(), 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("finish missing run = %v, want ErrStaleRun", err)
	} else if !strings.Contains(err.Error(), "run not found") {
		t.Fatalf("missing run error = %q, want run not found", err.Error())
	}
}

func TestSQLiteEnqueueRunRequiresNativeSession(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-enqueue.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	missing := uuid.New()
	if err := st.EnqueueRun(ctx, tenant, missing); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session = %v, want ErrNoSession", err)
	}
	if _, err := st.GetRun(ctx, tenant, missing); !errors.Is(err, ErrNoRun) {
		t.Fatalf("orphan run created: %v", err)
	}

	otherTenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, otherTenant, "runs-enqueue-other"); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if err := st.EnqueueRun(ctx, otherTenant, session); !errors.Is(err, ErrNoSession) {
		t.Fatalf("cross-tenant enqueue = %v, want ErrNoSession", err)
	}

	// An external session is refused before any run row is written.
	sqliteRunExec(t, st, tenant,
		`UPDATE sessions SET state_owner = 'external' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String())
	if err := st.EnqueueRun(ctx, tenant, session); !errors.Is(err, ErrExternalSession) {
		t.Fatalf("external enqueue = %v, want ErrExternalSession", err)
	}
	if _, err := st.GetRun(ctx, tenant, session); !errors.Is(err, ErrNoRun) {
		t.Fatalf("external session got a run row: %v", err)
	}
	// A claim never returns a pending row whose session became external.
	sqliteRunExec(t, st, tenant,
		`UPDATE sessions SET state_owner = 'keel' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String())
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("native enqueue after reset: %v", err)
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE sessions SET state_owner = 'external' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String())
	if _, err := st.ClaimRun(ctx, time.Second); !errors.Is(err, ErrNoRun) {
		t.Fatalf("claim returned an external session: %v", err)
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE sessions SET state_owner = 'keel' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String())
	if _, err := st.ClaimRun(ctx, time.Second); err != nil {
		t.Fatalf("claim after reset: %v", err)
	}
}

// TestSQLiteEnqueueRunPreservesLiveState pins the PG upsert policy: a repair
// enqueue must not reset a running attempt or bypass the placement queue.
func TestSQLiteEnqueueRunPreservesLiveState(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-upsert.db"))
	tenant, running := mustCreateSQLiteScope(t, st)
	queued, failed, done := uuid.New(), uuid.New(), uuid.New()
	for _, session := range []uuid.UUID{queued, failed, done} {
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session: %v", err)
		}
	}

	if err := st.EnqueueRun(ctx, tenant, running); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, running); err != nil {
		t.Fatal(err)
	}
	if run := mustSQLiteRun(t, st, tenant, running); run.Status != RunRunning || run.Attempts != 1 {
		t.Fatalf("repair enqueue reset a running row: %+v", run)
	}

	for _, session := range []uuid.UUID{queued, failed, done} {
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String())
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'failed' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), failed.String())
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'done' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), done.String())

	for _, session := range []uuid.UUID{queued, failed, done} {
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
	}
	if run := mustSQLiteRun(t, st, tenant, queued); run.Status != RunQueued {
		t.Fatalf("repair enqueue promoted a queued row: %+v", run)
	}
	for _, session := range []uuid.UUID{failed, done} {
		if run := mustSQLiteRun(t, st, tenant, session); run.Status != RunPending {
			t.Fatalf("repair enqueue did not return a terminal row to pending: %+v", run)
		}
	}
}

// TestSQLiteClaimSkipsExternalSession pins the PG claim predicate: an external
// session is never returned, even when its row is the oldest candidate, and a
// native row in the same tenant is still claimable.
func TestSQLiteClaimSkipsExternalSession(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-external.db"))
	tenant, external := mustCreateSQLiteScope(t, st)
	native := uuid.New()
	if err := st.CreateSession(ctx, tenant, native); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, external); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, native); err != nil {
		t.Fatal(err)
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET updated_at = 1 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), external.String())
	sqliteRunExec(t, st, tenant,
		`UPDATE sessions SET state_owner = 'external' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), external.String())

	run, err := st.ClaimRun(ctx, time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if run.SessionID != native {
		t.Fatalf("claim returned %s, want the native session %s", run.SessionID, native)
	}
	if status, err := st.FinishRun(ctx, tenant, native, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish native = %q, %v", status, err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); !errors.Is(err, ErrNoRun) {
		t.Fatalf("claim with only an external candidate = %v, want ErrNoRun", err)
	}
	if run := mustSQLiteRun(t, st, tenant, external); run.Status != RunPending {
		t.Fatalf("external row changed: %+v", run)
	}
}

// --- lease reclaim / attempt exhaustion ----------------------------------

func TestSQLiteClaimReclaimsExpiredLease(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-reclaim.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	first, err := st.ClaimRun(ctx, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if first.Reclaimed {
		t.Fatal("first claim reported a reclaim")
	}
	waitSQLiteLeaseExpiry(t, st, tenant, session)

	takeover, err := st.ClaimRun(ctx, 30*time.Second)
	if err != nil {
		t.Fatalf("takeover claim: %v", err)
	}
	if takeover.SessionID != session || takeover.Attempts != 2 || !takeover.Reclaimed || takeover.Status != RunRunning {
		t.Fatalf("takeover = %+v", takeover)
	}
	if takeover.LeaseUntil == nil || !takeover.LeaseUntil.After(*first.LeaseUntil) {
		t.Fatalf("takeover did not extend the lease: first=%v takeover=%v", first.LeaseUntil, takeover.LeaseUntil)
	}
	// The old attempt is fenced out.
	if _, err := st.FinishRun(ctx, tenant, session, 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("stale attempt finish = %v, want ErrStaleRun", err)
	}
	if status, err := st.FinishRun(ctx, tenant, session, 0, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("current attempt finish = %q, %v", status, err)
	}
}

func TestSQLiteClaimGlobalOrderAcrossTenants(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-fair.db"))
	tenantA, sessionA1 := mustCreateSQLiteScope(t, st)
	tenantA, sessionA2 := tenantA, uuid.New()
	if err := st.CreateSession(ctx, tenantA, sessionA2); err != nil {
		t.Fatal(err)
	}
	tenantB := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenantB, "runs-fair-b"); err != nil {
		t.Fatal(err)
	}
	sessionB := uuid.New()
	if err := st.CreateSession(ctx, tenantB, sessionB); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct {
		tenant  uuid.UUID
		session uuid.UUID
	}{
		{tenantA, sessionA1}, {tenantA, sessionA2}, {tenantB, sessionB},
	} {
		if err := st.EnqueueRun(ctx, pair.tenant, pair.session); err != nil {
			t.Fatal(err)
		}
	}
	// Deterministic global order: A/s2 (100) -> B (200) -> A/s1 (300). The
	// claim candidate read is a per-tenant oldest row, so this also proves the
	// cross-tenant merge, not just a single file's ORDER BY.
	sqliteRunExec(t, st, tenantA,
		`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantA.String(), sessionA1.String(), int64(300))
	sqliteRunExec(t, st, tenantA,
		`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantA.String(), sessionA2.String(), int64(100))
	sqliteRunExec(t, st, tenantB,
		`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantB.String(), sessionB.String(), int64(200))

	want := []struct {
		tenant  uuid.UUID
		session uuid.UUID
	}{{tenantA, sessionA2}, {tenantB, sessionB}, {tenantA, sessionA1}}
	for i, expect := range want {
		run, err := st.ClaimRun(ctx, time.Minute)
		if err != nil {
			t.Fatalf("claim %d: %v", i, err)
		}
		if run.TenantID != expect.tenant || run.SessionID != expect.session {
			t.Fatalf("claim %d = %s/%s, want %s/%s", i, run.TenantID, run.SessionID, expect.tenant, expect.session)
		}
	}
	if _, err := st.ClaimRun(ctx, time.Minute); !errors.Is(err, ErrNoRun) {
		t.Fatalf("claim on an empty queue = %v, want ErrNoRun", err)
	}
}

func TestSQLiteClaimTwoWorkersSingleWinner(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-race.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}

	const workers = 8
	start := make(chan struct{})
	results := make(chan struct {
		run Run
		err error
	}, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			run, err := st.ClaimRun(ctx, 30*time.Second)
			results <- struct {
				run Run
				err error
			}{run, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	for result := range results {
		switch {
		case result.err == nil:
			winners++
			if result.run.SessionID != session || result.run.Attempts != 1 {
				t.Fatalf("winner = %+v", result.run)
			}
		case errors.Is(result.err, ErrNoRun):
			// expected loser
		default:
			t.Fatalf("loser error = %v, want ErrNoRun", result.err)
		}
	}
	if winners != 1 {
		t.Fatalf("claim winners = %d, want exactly 1", winners)
	}
	run := mustSQLiteRun(t, st, tenant, session)
	if run.Status != RunRunning || run.Attempts != 1 {
		t.Fatalf("run after race = %+v", run)
	}
}

// --- finish policy --------------------------------------------------------

func TestSQLiteFinishRunRetryAndExhaustion(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-finish.db"))
	tenant, retry := mustCreateSQLiteScope(t, st)
	if err := st.EnqueueRun(ctx, tenant, retry); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	status, err := st.FinishRun(ctx, tenant, retry, 0, errors.New("model stream failed"), 3, 1)
	if err != nil || status != RunPending {
		t.Fatalf("retryable failure = %q, %v; want pending", status, err)
	}
	row := mustSQLiteRun(t, st, tenant, retry)
	if row.Status != RunPending || row.LastError != "model stream failed" || row.LeaseUntil != nil || row.Attempts != 1 {
		t.Fatalf("row after failure = %+v", row)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if status, err := st.FinishRun(ctx, tenant, retry, 0, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("retry success = %q, %v; want done", status, err)
	}

	exhausted := uuid.New()
	if err := st.CreateSession(ctx, tenant, exhausted); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, exhausted); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if status, err := st.FinishRun(ctx, tenant, exhausted, 0, errors.New("first"), 2, 1); err != nil || status != RunPending {
		t.Fatalf("attempt 1 of 2 = %q, %v; want pending", status, err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if status, err := st.FinishRun(ctx, tenant, exhausted, 0, errors.New("second"), 2, 2); err != nil || status != RunFailed {
		t.Fatalf("attempt 2 of 2 = %q, %v; want failed", status, err)
	}
	if row := mustSQLiteRun(t, st, tenant, exhausted); row.Status != RunFailed || row.Attempts != 2 || row.LastError != "second" {
		t.Fatalf("exhausted row = %+v", row)
	}
}

func TestSQLiteFinishRunNewInputAndReadThrough(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-watermark.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	// The run read seq 1; a newer user message arrived while it ran.
	first, err := st.AppendEvent(ctx, tenant, session, EventUserMessage, map[string]string{"text": "one"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, EventUserMessage, map[string]string{"text": "two"}); err != nil {
		t.Fatal(err)
	}
	if status, err := st.FinishRun(ctx, tenant, session, first, nil, 3, 1); err != nil || status != RunPending {
		t.Fatalf("finish with newer input = %q, %v; want pending", status, err)
	}

	// The run's own commits push the cursor past input that was never read.
	// readThrough keeps the unread input visible even when cursor > it.
	mid := uuid.New()
	if err := st.CreateSession(ctx, tenant, mid); err != nil {
		t.Fatal(err)
	}
	seedSeq, err := st.AppendEvent(ctx, tenant, mid, EventUserMessage, map[string]string{"text": "seed"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, mid); err != nil {
		t.Fatal(err)
	}
	claimSQLiteRun(t, st, tenant, mid, time.Minute)
	if _, err := st.AppendEvent(ctx, tenant, mid, EventAssistantMessage, map[string]string{"text": "own commit"}); err != nil {
		t.Fatal(err)
	}
	unreadSeq, err := st.AppendEvent(ctx, tenant, mid, EventUserMessage, map[string]string{"text": "unread"})
	if err != nil {
		t.Fatal(err)
	}
	// cursor covers the unread message, readThrough=seedSeq does not.
	if status, err := st.FinishRunAfter(ctx, tenant, mid, unreadSeq, seedSeq, nil, 3, 1); err != nil || status != RunPending {
		t.Fatalf("finish after readThrough %d = %q, %v; want pending", seedSeq, status, err)
	}
	claimSQLiteRun(t, st, tenant, mid, time.Minute)
	if status, err := st.FinishRunAfter(ctx, tenant, mid, unreadSeq, unreadSeq, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("finish after readThrough %d = %q, %v; want done", unreadSeq, status, err)
	}
	if row := mustSQLiteRun(t, st, tenant, mid); row.CursorSeq != unreadSeq || row.Status != RunDone {
		t.Fatalf("watermark row = %+v, want cursor %d", row, unreadSeq)
	}

	// readThrough <= 0 and readThrough > cursor both fall back to cursor.
	for _, tc := range []struct {
		name        string
		readThrough int64
	}{
		{"non-positive", 0},
		{"past cursor", 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallback := uuid.New()
			if err := st.CreateSession(ctx, tenant, fallback); err != nil {
				t.Fatal(err)
			}
			if _, err := st.AppendEvent(ctx, tenant, fallback, EventUserMessage, map[string]string{"text": "only"}); err != nil {
				t.Fatal(err)
			}
			if err := st.EnqueueRun(ctx, tenant, fallback); err != nil {
				t.Fatal(err)
			}
			claimSQLiteRun(t, st, tenant, fallback, time.Minute)
			if status, err := st.FinishRunAfter(ctx, tenant, fallback, 1, tc.readThrough, nil, 3, 1); err != nil || status != RunDone {
				t.Fatalf("fallback readThrough %d = %q, %v; want done", tc.readThrough, status, err)
			}
		})
	}
}

// --- suspend / resume -----------------------------------------------------

func TestSQLiteRequeueRun(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-requeue.db"))
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "runs-requeue"); err != nil {
		t.Fatal(err)
	}
	newSession := func() uuid.UUID {
		t.Helper()
		session := uuid.New()
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		return session
	}
	enqueueAndClaim := func(session uuid.UUID, lease time.Duration) {
		t.Helper()
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		claimSQLiteRun(t, st, tenant, session, lease)
	}

	if outcome, err := st.RequeueRun(ctx, tenant, uuid.New()); err != nil || outcome.Status != "no_run" {
		t.Fatalf("missing run = %+v, %v; want no_run", outcome, err)
	}
	if _, err := st.RequeueRun(ctx, uuid.Nil, uuid.New()); err == nil {
		t.Fatal("nil tenant was accepted")
	}

	pending := newSession()
	if err := st.EnqueueRun(ctx, tenant, pending); err != nil {
		t.Fatal(err)
	}
	if outcome, err := st.RequeueRun(ctx, tenant, pending); err != nil || outcome.Status != "pending" || outcome.Attempts != 0 {
		t.Fatalf("pending requeue = %+v, %v", outcome, err)
	}

	live := newSession()
	enqueueAndClaim(live, time.Minute)
	if outcome, err := st.RequeueRun(ctx, tenant, live); err != nil || outcome.Status != "running" || outcome.Attempts != 1 {
		t.Fatalf("live requeue = %+v, %v", outcome, err)
	}
	if run := mustSQLiteRun(t, st, tenant, live); run.Status != RunRunning || run.Attempts != 1 {
		t.Fatalf("live requeue changed the row: %+v", run)
	}

	expired := newSession()
	enqueueAndClaim(expired, time.Minute)
	expireSQLiteRunLease(t, st, tenant, expired)
	if outcome, err := st.RequeueRun(ctx, tenant, expired); err != nil || outcome.Status != "requeued" || outcome.Attempts != 0 {
		t.Fatalf("expired requeue = %+v, %v", outcome, err)
	}
	row := mustSQLiteRun(t, st, tenant, expired)
	if row.Status != RunPending || row.Attempts != 0 || row.LeaseUntil != nil || row.LastError != "" {
		t.Fatalf("requeued row = %+v", row)
	}
	if pendingInput := sqliteRunInt(t, st, tenant,
		`SELECT pending_input FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), expired.String()); pendingInput != 1 {
		t.Fatalf("requeued pending_input = %d, want 1", pendingInput)
	}

	failed := newSession()
	if err := st.EnqueueRun(ctx, tenant, failed); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.ParkRun(ctx, tenant, failed, "manual"); err != nil || !changed {
		t.Fatalf("park failed setup = %v, %v", changed, err)
	}
	if outcome, err := st.RequeueRun(ctx, tenant, failed); err != nil || outcome.Status != "requeued" {
		t.Fatalf("failed requeue = %+v, %v", outcome, err)
	}

	queued := newSession()
	if err := st.EnqueueRun(ctx, tenant, queued); err != nil {
		t.Fatal(err)
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String())
	if outcome, err := st.RequeueRun(ctx, tenant, queued); err != nil || outcome.Status != "pending" {
		t.Fatalf("queued requeue = %+v, %v", outcome, err)
	}
	if status := sqliteRunText(t, st, tenant,
		`SELECT status FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String()); status != RunQueued {
		t.Fatalf("queued row became %q, want queued (resume must not bypass placement)", status)
	}

	done := newSession()
	enqueueAndClaim(done, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, done, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish done setup = %q, %v", status, err)
	}
	if outcome, err := st.RequeueRun(ctx, tenant, done); err != nil || outcome.Status != "done" {
		t.Fatalf("done requeue = %+v, %v", outcome, err)
	}
	if status := sqliteRunText(t, st, tenant,
		`SELECT status FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), done.String()); status != RunDone {
		t.Fatalf("done run was reopened to %q", status)
	}

	unknown := newSession()
	if err := st.EnqueueRun(ctx, tenant, unknown); err != nil {
		t.Fatal(err)
	}
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'canceling' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), unknown.String())
	if outcome, err := st.RequeueRun(ctx, tenant, unknown); err != nil || outcome.Status != "canceled" {
		t.Fatalf("canceling requeue = %+v, %v; must not reopen a canceling run", outcome, err)
	}
}

func TestSQLiteCancelQueuedRun(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-cancel.db"))
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "runs-cancel"); err != nil {
		t.Fatal(err)
	}
	newPending := func() uuid.UUID {
		t.Helper()
		session := uuid.New()
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		return session
	}

	if cancelled, status, err := st.CancelQueuedRun(ctx, uuid.Nil, uuid.New(), "x"); !errors.Is(err, ErrNoSession) || cancelled || status != "" {
		t.Fatalf("nil tenant cancel = %v, %q, %v", cancelled, status, err)
	}
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, uuid.New(), "x"); err != nil || cancelled || status != "" {
		t.Fatalf("missing run cancel = %v, %q, %v", cancelled, status, err)
	}

	pending := newPending()
	cancelled, status, err := st.CancelQueuedRun(ctx, tenant, pending, "  operator stop  ")
	if err != nil || !cancelled || status != RunCanceled {
		t.Fatalf("pending cancel = %v, %q, %v", cancelled, status, err)
	}
	row := mustSQLiteRun(t, st, tenant, pending)
	if row.Status != RunCanceled || row.LastError != "operator stop" {
		t.Fatalf("cancelled row = %+v", row)
	}
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, pending, "again"); err != nil || cancelled || status != RunCanceled {
		t.Fatalf("repeat cancel = %v, %q, %v", cancelled, status, err)
	}

	queued := newPending()
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String())
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, queued, ""); err != nil || !cancelled || status != RunCanceled {
		t.Fatalf("queued cancel = %v, %q, %v", cancelled, status, err)
	}
	if lastError := sqliteRunText(t, st, tenant,
		`SELECT COALESCE(last_error, '') FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String()); lastError != "cancelled" {
		t.Fatalf("empty cancel reason = %q, want cancelled", lastError)
	}

	running := newPending()
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, running, "stop"); err != nil || cancelled || status != RunRunning {
		t.Fatalf("running cancel = %v, %q, %v; a running attempt is RunControl's job", cancelled, status, err)
	}
	if run := mustSQLiteRun(t, st, tenant, running); run.Status != RunRunning || run.LastError != "" {
		t.Fatalf("running cancel changed the row: %+v", run)
	}
}

func TestSQLiteParkRun(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-park.db"))
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "runs-park"); err != nil {
		t.Fatal(err)
	}
	newPending := func() uuid.UUID {
		t.Helper()
		session := uuid.New()
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		return session
	}

	if changed, err := st.ParkRun(ctx, uuid.Nil, uuid.New(), "x"); err == nil || changed {
		t.Fatalf("nil tenant park = %v, %v", changed, err)
	}
	if changed, err := st.ParkRun(ctx, tenant, uuid.New(), "x"); err != nil || changed {
		t.Fatalf("missing park = %v, %v", changed, err)
	}

	pending := newPending()
	if changed, err := st.ParkRun(ctx, tenant, pending, "manual review"); err != nil || !changed {
		t.Fatalf("pending park = %v, %v", changed, err)
	}
	if run := mustSQLiteRun(t, st, tenant, pending); run.Status != RunFailed || run.LastError != "manual review" || run.LeaseUntil != nil {
		t.Fatalf("parked row = %+v", run)
	}

	queued := newPending()
	sqliteRunExec(t, st, tenant,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), queued.String())
	if changed, err := st.ParkRun(ctx, tenant, queued, "x"); err != nil || changed {
		t.Fatalf("queued park = %v, %v; placement owns queued rows", changed, err)
	}

	live := newPending()
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.ParkRun(ctx, tenant, live, "must not kill"); err != nil || changed {
		t.Fatalf("live park = %v, %v", changed, err)
	}
	if run := mustSQLiteRun(t, st, tenant, live); run.Status != RunRunning {
		t.Fatalf("live park changed the row: %+v", run)
	}

	expired := newPending()
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	expireSQLiteRunLease(t, st, tenant, expired)
	if changed, err := st.ParkRun(ctx, tenant, expired, "crashed"); err != nil || !changed {
		t.Fatalf("expired park = %v, %v", changed, err)
	}
	if run := mustSQLiteRun(t, st, tenant, expired); run.Status != RunFailed || run.LastError != "crashed" || run.LeaseUntil != nil {
		t.Fatalf("parked expired row = %+v", run)
	}
}

// --- operator reads -------------------------------------------------------

func TestSQLiteCountPendingRuns(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-depth.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenantB, "runs-depth-b"); err != nil {
		t.Fatal(err)
	}
	sessionB1, sessionB2 := uuid.New(), uuid.New()
	for _, session := range []uuid.UUID{sessionB1, sessionB2} {
		if err := st.CreateSession(ctx, tenantB, session); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 0 {
		t.Fatalf("empty queue = %d, %v", pending, err)
	}
	if err := st.EnqueueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenantB, sessionB1); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenantB, sessionB2); err != nil {
		t.Fatal(err)
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 3 {
		t.Fatalf("pending after enqueue = %d, %v; want 3", pending, err)
	}
	if _, err := st.ClaimRun(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 2 {
		t.Fatalf("pending after claim = %d, %v; want 2", pending, err)
	}

	// An uninitialized tenant (catalog row only, no file) contributes nothing
	// and must not be opened by the count.
	idle := uuid.New()
	if _, err := st.CreateTenantReport(ctx, idle, "runs-depth-idle"); err != nil {
		t.Fatal(err)
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 2 {
		t.Fatalf("pending after idle tenant = %d, %v; want 2", pending, err)
	}
	if n := sqliteBackendOf(t, st).openTenantFiles(); n != 2 {
		t.Fatalf("open tenant files = %d, want 2 (idle tenant must stay closed)", n)
	}
}

func TestSQLiteListSupervisorRuns(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-supervisor.db"))
	tenantA, pendingA := mustCreateSQLiteScope(t, st)
	tenantB := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenantB, "runs-supervisor-b"); err != nil {
		t.Fatal(err)
	}
	pendingB, runningB, failedB, failedOldB, doneA, queuedA := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, session := range []uuid.UUID{pendingB, runningB, failedB, failedOldB} {
		if err := st.CreateSession(ctx, tenantB, session); err != nil {
			t.Fatal(err)
		}
	}
	for _, session := range []uuid.UUID{doneA, queuedA} {
		if err := st.CreateSession(ctx, tenantA, session); err != nil {
			t.Fatal(err)
		}
	}

	enqueue := func(tenant, session uuid.UUID) {
		t.Helper()
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
	}
	enqueue(tenantA, pendingA)
	enqueue(tenantB, pendingB)
	enqueue(tenantB, runningB)
	enqueue(tenantB, failedB)
	enqueue(tenantB, failedOldB)
	enqueue(tenantA, doneA)
	enqueue(tenantA, queuedA)

	// Claim in deterministic order: set B/running oldest, then claim; finish A/done.
	sqliteRunExec(t, st, tenantB,
		`UPDATE runs SET updated_at = 10 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantB.String(), runningB.String())
	if run, err := st.ClaimRun(ctx, time.Minute); err != nil || run.SessionID != runningB {
		t.Fatalf("claim running setup = %+v, %v", run, err)
	}
	sqliteRunExec(t, st, tenantA,
		`UPDATE runs SET updated_at = 11 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantA.String(), doneA.String())
	// Claim A/done (older than the pending rows now), then finish it.
	if run, err := st.ClaimRun(ctx, time.Minute); err != nil || run.SessionID != doneA {
		t.Fatalf("claim done setup = %+v, %v", run, err)
	}
	if status, err := st.FinishRun(ctx, tenantA, doneA, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish done setup = %q, %v", status, err)
	}
	if changed, err := st.ParkRun(ctx, tenantB, failedB, "parked"); err != nil || !changed {
		t.Fatalf("park failed setup = %v, %v", changed, err)
	}
	if changed, err := st.ParkRun(ctx, tenantB, failedOldB, "old"); err != nil || !changed {
		t.Fatalf("park old failed setup = %v, %v", changed, err)
	}
	sqliteRunExec(t, st, tenantB,
		`UPDATE runs SET updated_at = 1 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantB.String(), failedOldB.String())
	sqliteRunExec(t, st, tenantA,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantA.String(), queuedA.String())

	want := map[uuid.UUID]bool{
		pendingA: true, pendingB: true, runningB: true, failedB: true,
	}
	runs, err := st.ListSupervisorRuns(ctx, 200, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	seen := make(map[uuid.UUID]bool)
	for _, run := range runs {
		seen[run.SessionID] = true
		if !want[run.SessionID] {
			t.Fatalf("supervisor list included %s (%s); want only pending/running/recent failed", run.SessionID, run.Status)
		}
	}
	for session := range want {
		if !seen[session] {
			t.Fatalf("supervisor list missed %s", session)
		}
	}
	for i := 1; i < len(runs); i++ {
		prev, cur := runs[i-1], runs[i]
		if cur.UpdatedAt.Before(prev.UpdatedAt) {
			t.Fatalf("list not ordered at %d: %s > %s", i, prev.UpdatedAt, cur.UpdatedAt)
		}
		if cur.UpdatedAt.Equal(prev.UpdatedAt) {
			prevKey := prev.TenantID.String() + "/" + prev.SessionID.String()
			curKey := cur.TenantID.String() + "/" + cur.SessionID.String()
			if curKey <= prevKey {
				t.Fatalf("list tie-break not ordered at %d: %s <= %s", i, curKey, prevKey)
			}
		}
	}

	// Keyset pagination with a one-row page must return every visible row once
	// and in the same order, including rows that share updated_at.
	var paged []SupervisorRun
	var after *SupervisorCursor
	for {
		page, err := st.ListSupervisorRuns(ctx, 1, after)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		if len(page) == 0 {
			break
		}
		paged = append(paged, page[0])
		after = &SupervisorCursor{
			UpdatedAt: page[0].UpdatedAt, TenantID: page[0].TenantID, SessionID: page[0].SessionID,
		}
		if len(paged) > 100 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(paged) != len(runs) {
		t.Fatalf("paged rows = %d, want %d", len(paged), len(runs))
	}
	seen = make(map[uuid.UUID]bool)
	for i, run := range paged {
		if seen[run.SessionID] {
			t.Fatalf("pagination repeated %s", run.SessionID)
		}
		seen[run.SessionID] = true
		if run.SessionID != runs[i].SessionID {
			t.Fatalf("pagination order at %d = %s, want %s", i, run.SessionID, runs[i].SessionID)
		}
	}

	// Identical timestamps across tenants/sessions still paginate without
	// skips or duplicates. The value stays inside the failed-run lookback so
	// the failed row is part of the tie.
	tiedAt := time.Now().Add(-time.Hour).UnixMicro()
	for _, pair := range []struct {
		tenant  uuid.UUID
		session uuid.UUID
	}{
		{tenantA, pendingA}, {tenantB, pendingB}, {tenantB, runningB}, {tenantB, failedB},
	} {
		sqliteRunExec(t, st, pair.tenant,
			`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
			pair.tenant.String(), pair.session.String(), tiedAt)
	}
	var tied []uuid.UUID
	after = nil
	for {
		page, err := st.ListSupervisorRuns(ctx, 1, after)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		tied = append(tied, page[0].SessionID)
		after = &SupervisorCursor{UpdatedAt: page[0].UpdatedAt, TenantID: page[0].TenantID, SessionID: page[0].SessionID}
		if len(tied) > 20 {
			t.Fatal("tie pagination did not terminate")
		}
	}
	if len(tied) != 4 {
		t.Fatalf("tied rows = %d, want 4", len(tied))
	}
	seen = make(map[uuid.UUID]bool)
	for _, session := range tied {
		if seen[session] {
			t.Fatalf("tie pagination repeated %s", session)
		}
		seen[session] = true
	}
}

// --- tenant isolation and restart ----------------------------------------

func TestSQLiteRunTenantIsolation(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "runs-tenant.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenantB, "runs-tenant-b"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenantB, sessionA); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenantA, sessionA); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetRun(ctx, tenantB, sessionA); !errors.Is(err, ErrNoRun) {
		t.Fatalf("foreign get = %v, want ErrNoRun", err)
	}
	if outcome, err := st.RequeueRun(ctx, tenantB, sessionA); err != nil || outcome.Status != "no_run" {
		t.Fatalf("foreign requeue = %+v, %v; want no_run", outcome, err)
	}
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenantB, sessionA, "foreign"); err != nil || cancelled || status != "" {
		t.Fatalf("foreign cancel = %v, %q, %v", cancelled, status, err)
	}
	if changed, err := st.ParkRun(ctx, tenantB, sessionA, "foreign"); err != nil || changed {
		t.Fatalf("foreign park = %v, %v", changed, err)
	}
	if _, err := st.FinishRun(ctx, tenantB, sessionA, 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("foreign finish = %v, want ErrStaleRun", err)
	}
	if run := mustSQLiteRun(t, st, tenantA, sessionA); run.Status != RunPending || run.LastError != "" {
		t.Fatalf("tenant A row changed by tenant B operations: %+v", run)
	}

	// The same session id in tenant B is its own row; writing it never changes
	// tenant A's row.
	if err := st.EnqueueRun(ctx, tenantB, sessionA); err != nil {
		t.Fatal(err)
	}
	aRun := mustSQLiteRun(t, st, tenantA, sessionA)
	bRun := mustSQLiteRun(t, st, tenantB, sessionA)
	if aRun.Status != RunPending || bRun.Status != RunPending {
		t.Fatalf("same-id rows = A:%+v B:%+v", aRun, bRun)
	}
	// Claim in deterministic order: B first, finish it, then A must still be
	// pending (attempt 0).
	sqliteRunExec(t, st, tenantB,
		`UPDATE runs SET updated_at = 1 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantB.String(), sessionA.String())
	if run, err := st.ClaimRun(ctx, time.Minute); err != nil || run.TenantID != tenantB {
		t.Fatalf("claim B = %+v, %v", run, err)
	}
	if status, err := st.FinishRun(ctx, tenantB, sessionA, 0, errors.New("B failed"), 1, 1); err != nil || status != RunFailed {
		t.Fatalf("finish B = %q, %v", status, err)
	}
	if run := mustSQLiteRun(t, st, tenantA, sessionA); run.Status != RunPending || run.Attempts != 0 || run.LastError != "" {
		t.Fatalf("tenant A row changed: %+v", run)
	}
}

func TestSQLiteRunRestartDurability(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs-restart.db")
	st := openSQLiteTestStore(t, path)
	tenant, claimed := mustCreateSQLiteScope(t, st)
	pending := uuid.New()
	if err := st.CreateSession(ctx, tenant, pending); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, claimed); err != nil {
		t.Fatal(err)
	}
	claim, err := st.ClaimRun(ctx, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claim.SessionID != claimed || claim.Attempts != 1 {
		t.Fatalf("claim before restart = %+v", claim)
	}
	if err := st.EnqueueRun(ctx, tenant, pending); err != nil {
		t.Fatal(err)
	}
	st.Close()

	reopened := openSQLiteTestStore(t, path)
	run := mustSQLiteRun(t, reopened, tenant, claimed)
	if run.Status != RunRunning || run.Attempts != 1 || run.LeaseUntil == nil {
		t.Fatalf("running row after restart = %+v", run)
	}
	if pendingCount, err := reopened.CountPendingRuns(ctx); err != nil || pendingCount != 1 {
		t.Fatalf("pending after restart = %d, %v; want 1", pendingCount, err)
	}
	next, err := reopened.ClaimRun(ctx, time.Minute)
	if err != nil {
		t.Fatalf("claim after restart: %v", err)
	}
	if next.SessionID != pending || next.Attempts != 1 {
		t.Fatalf("claim after restart = %+v", next)
	}
	if status, err := reopened.FinishRun(ctx, tenant, pending, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish after restart = %q, %v", status, err)
	}

	// An expired lease is also durable across a restart: the next process takes
	// the row over and reports the reclaim.
	expireSQLiteRunLease(t, reopened, tenant, claimed)
	reopened.Close()
	third := openSQLiteTestStore(t, path)
	takeover, err := third.ClaimRun(ctx, time.Minute)
	if err != nil {
		t.Fatalf("takeover after restart: %v", err)
	}
	if takeover.SessionID != claimed || takeover.Attempts != 2 || !takeover.Reclaimed {
		t.Fatalf("takeover after restart = %+v", takeover)
	}
	third.Close()
	fourth := openSQLiteTestStore(t, path)
	if run := mustSQLiteRun(t, fourth, tenant, claimed); run.Status != RunRunning || run.Attempts != 2 {
		t.Fatalf("takeover did not survive restart: %+v", run)
	}
}
