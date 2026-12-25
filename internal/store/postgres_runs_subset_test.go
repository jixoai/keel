//go:build pgtest

package store

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// openIsolatedPGStore opens a throwaway PostgreSQL database for the run
// regression. The legacy ClaimRun/CountPendingRuns/ListSupervisorRuns are
// global queue readers: sharing the suite's database makes their assertions
// depend on other packages' runs. A dedicated database keeps the same SQL and
// the same code path (Open applies schema, kernel columns and RLS) while making
// the global queue deterministic.
func openIsolatedPGStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	name := "keel_runs_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	var st *Store
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if st != nil {
			st.Close()
		}
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Logf("drop database %s: %v", name, err)
		}
		_ = admin.Close(cleanupCtx)
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	parsed.Path = "/" + name
	st, err = Open(ctx, Config{DSN: parsed.String()})
	if err != nil {
		t.Fatalf("open isolated store: %v", err)
	}
	applyKernelSchema(t, st)
	return st
}

func pgRunExec(t *testing.T, st *Store, statement string, args ...any) {
	t.Helper()
	if _, err := st.PoolForTest().Exec(context.Background(), statement, args...); err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
}

func pgRunInt(t *testing.T, st *Store, statement string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.PoolForTest().QueryRow(context.Background(), statement, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return n
}

func pgRunString(t *testing.T, st *Store, statement string, args ...any) string {
	t.Helper()
	var s string
	if err := st.PoolForTest().QueryRow(context.Background(), statement, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return s
}

func pgRunTime(t *testing.T, st *Store, statement string, args ...any) time.Time {
	t.Helper()
	var at time.Time
	if err := st.PoolForTest().QueryRow(context.Background(), statement, args...).Scan(&at); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return at
}

// TestPostgresRunMethodsRegression pins the run/queue/lease/supervisor methods
// against real PostgreSQL. It is the reference behavior the SQLite
// implementation must match: states, attempts, lease expiry, read-through,
// retryable failure, idempotency and the stale-attempt error strings.
func TestPostgresRunMethodsRegression(t *testing.T) {
	st := openIsolatedPGStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "pg-runs"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	newSession := func() uuid.UUID {
		t.Helper()
		session := uuid.New()
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session: %v", err)
		}
		return session
	}
	var rank int
	// claimSession makes the requested run the oldest candidate, then claims.
	// The global queue is isolated to this database, but several pending rows
	// exist by the later phases, so ordering must be explicit.
	claimSession := func(session uuid.UUID, lease time.Duration) Run {
		t.Helper()
		rank++
		pgRunExec(t, st,
			`UPDATE runs SET updated_at = now() - make_interval(secs => $3)
			  WHERE tenant_id = $1 AND session_id = $2`,
			tenant, session, 100000+rank)
		run, err := st.ClaimRun(ctx, lease)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if run.TenantID != tenant || run.SessionID != session {
			t.Fatalf("claim returned %s/%s, want %s/%s", run.TenantID, run.SessionID, tenant, session)
		}
		return run
	}
	enqueue := func(session uuid.UUID) {
		t.Helper()
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	// --- enqueue requires a native session --------------------------------
	if err := st.EnqueueRun(ctx, tenant, uuid.New()); !errors.Is(err, ErrNoSession) {
		t.Fatalf("enqueue missing session = %v, want ErrNoSession", err)
	}

	// --- lifecycle: enqueue -> claim -> renew -> finish -------------------
	s1 := newSession()
	enqueue(s1)
	run, err := st.GetRun(ctx, tenant, s1)
	if err != nil || run.Status != RunPending || run.Attempts != 0 || run.CursorSeq != 0 || run.LeaseUntil != nil {
		t.Fatalf("enqueued run = %+v, %v", run, err)
	}
	enqueue(s1) // repair enqueue of pending is a no-op
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 1 {
		t.Fatalf("pending after enqueue = %d, %v; want 1", pending, err)
	}
	claimed := claimSession(s1, time.Minute)
	if claimed.Status != RunRunning || claimed.Attempts != 1 || claimed.Reclaimed || claimed.LeaseUntil == nil {
		t.Fatalf("claimed = %+v", claimed)
	}
	if pending, err := st.CountPendingRuns(ctx); err != nil || pending != 0 {
		t.Fatalf("pending after claim = %d, %v; want 0", pending, err)
	}
	if _, err := st.ClaimRun(ctx, time.Second); !errors.Is(err, ErrNoRun) {
		t.Fatalf("claim with live lease = %v, want ErrNoRun", err)
	}
	leaseBefore := pgRunTime(t, st,
		`SELECT a.lease_until FROM run_attempts a WHERE a.tenant_id = $1 AND a.run_id = (SELECT s.head_run_id FROM sessions s WHERE s.tenant_id = $1 AND s.session_id = $2) AND a.status IN ('running', 'canceling') ORDER BY a.lease_epoch DESC LIMIT 1`, tenant, s1)
	time.Sleep(10 * time.Millisecond)
	if err := st.RenewLease(ctx, tenant, s1, 2*time.Minute); err != nil {
		t.Fatalf("renew: %v", err)
	}
	leaseAfter := pgRunTime(t, st,
		`SELECT a.lease_until FROM run_attempts a WHERE a.tenant_id = $1 AND a.run_id = (SELECT s.head_run_id FROM sessions s WHERE s.tenant_id = $1 AND s.session_id = $2) AND a.status IN ('running', 'canceling') ORDER BY a.lease_epoch DESC LIMIT 1`, tenant, s1)
	if !leaseAfter.After(leaseBefore) {
		t.Fatalf("renew did not extend the lease: %s -> %s", leaseBefore, leaseAfter)
	}
	if err := st.RenewLease(ctx, tenant, uuid.New(), time.Minute); err != nil {
		t.Fatalf("renew missing run = %v, want nil (PG no-op)", err)
	}
	userSeq, err := st.AppendEvent(ctx, tenant, s1, EventUserMessage, map[string]string{"text": "one"})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if status, err := st.FinishRun(ctx, tenant, s1, userSeq, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish = %q, %v; want done", status, err)
	}
	done, err := st.GetRun(ctx, tenant, s1)
	if err != nil || done.Status != RunDone || done.CursorSeq != userSeq || done.LeaseUntil != nil || done.LastError != "" {
		t.Fatalf("finished run = %+v, %v", done, err)
	}
	_, staleErr := st.FinishRun(ctx, tenant, s1, 0, errors.New("zombie"), 3, 1)
	if !errors.Is(staleErr, ErrStaleRun) {
		t.Fatalf("zombie finish = %v, want ErrStaleRun", staleErr)
	}
	if !strings.Contains(staleErr.Error(), "have status=done attempts=1, want running attempts=1") {
		t.Fatalf("stale error = %q", staleErr.Error())
	}
	if _, err := st.FinishRun(ctx, tenant, uuid.New(), 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("finish missing run = %v, want ErrStaleRun", err)
	} else if !strings.Contains(err.Error(), "run not found") {
		t.Fatalf("missing run error = %q", err.Error())
	}

	// --- lease expiry takeover --------------------------------------------
	s2 := newSession()
	enqueue(s2)
	firstClaim := claimSession(s2, 20*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	takeover := claimSession(s2, time.Minute)
	if takeover.Attempts != 2 || !takeover.Reclaimed {
		t.Fatalf("takeover = %+v", takeover)
	}
	if !takeover.LeaseUntil.After(*firstClaim.LeaseUntil) {
		t.Fatalf("takeover lease not extended: %v -> %v", firstClaim.LeaseUntil, takeover.LeaseUntil)
	}
	if _, err := st.FinishRun(ctx, tenant, s2, 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("stale attempt finish = %v, want ErrStaleRun", err)
	}
	if status, err := st.FinishRun(ctx, tenant, s2, 0, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("current attempt finish = %q, %v", status, err)
	}

	// --- retryable failure and attempt exhaustion -------------------------
	s3 := newSession()
	enqueue(s3)
	claimSession(s3, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, s3, 0, errors.New("model stream failed"), 3, 1); err != nil || status != RunPending {
		t.Fatalf("retryable finish = %q, %v; want pending", status, err)
	}
	if row, err := st.GetRun(ctx, tenant, s3); err != nil || row.Status != RunPending || row.LastError != "model stream failed" || row.LeaseUntil != nil {
		t.Fatalf("row after failure = %+v, %v", row, err)
	}
	claimSession(s3, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, s3, 0, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("retry success = %q, %v", status, err)
	}
	s4 := newSession()
	enqueue(s4)
	claimSession(s4, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, s4, 0, errors.New("always"), 1, 1); err != nil || status != RunFailed {
		t.Fatalf("exhausted finish = %q, %v; want failed", status, err)
	}

	// --- readThrough ------------------------------------------------------
	s5 := newSession()
	oneSeq, err := st.AppendEvent(ctx, tenant, s5, EventUserMessage, map[string]string{"text": "one"})
	if err != nil {
		t.Fatal(err)
	}
	enqueue(s5)
	claimSession(s5, time.Minute)
	twoSeq, err := st.AppendEvent(ctx, tenant, s5, EventUserMessage, map[string]string{"text": "two"})
	if err != nil {
		t.Fatal(err)
	}
	if status, err := st.FinishRunAfter(ctx, tenant, s5, twoSeq, oneSeq, nil, 3, 1); err != nil || status != RunPending {
		t.Fatalf("finish after readThrough 1 = %q, %v; want pending", status, err)
	}
	claimSession(s5, time.Minute)
	if status, err := st.FinishRunAfter(ctx, tenant, s5, twoSeq, twoSeq, nil, 3, 2); err != nil || status != RunDone {
		t.Fatalf("finish after readThrough 2 = %q, %v; want done", status, err)
	}

	// --- requeue ----------------------------------------------------------
	if outcome, err := st.RequeueRun(ctx, tenant, uuid.New()); err != nil || outcome.Status != "no_run" {
		t.Fatalf("requeue missing = %+v, %v", outcome, err)
	}
	s6 := newSession()
	enqueue(s6)
	if outcome, err := st.RequeueRun(ctx, tenant, s6); err != nil || outcome.Status != "pending" {
		t.Fatalf("requeue pending = %+v, %v", outcome, err)
	}
	s7 := newSession()
	enqueue(s7)
	claimSession(s7, time.Minute)
	if outcome, err := st.RequeueRun(ctx, tenant, s7); err != nil || outcome.Status != "running" || outcome.Attempts != 1 {
		t.Fatalf("requeue live = %+v, %v", outcome, err)
	}
	s8 := newSession()
	enqueue(s8)
	claimSession(s8, 20*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	if outcome, err := st.RequeueRun(ctx, tenant, s8); err != nil || outcome.Status != "requeued" || outcome.Attempts != 0 {
		t.Fatalf("requeue expired = %+v, %v", outcome, err)
	}
	if row, err := st.GetRun(ctx, tenant, s8); err != nil || row.Status != RunPending || row.Attempts != 0 || row.LastError != "" {
		t.Fatalf("requeued row = %+v, %v", row, err)
	}
	if pendingInput := pgRunInt(t, st,
		`SELECT CASE WHEN pending_input THEN 1 ELSE 0 END FROM runs WHERE tenant_id = $1 AND session_id = $2`,
		tenant, s8); pendingInput != 1 {
		t.Fatalf("requeued pending_input = %d, want 1", pendingInput)
	}
	s9 := newSession()
	enqueue(s9)
	if changed, err := st.ParkRun(ctx, tenant, s9, "manual"); err != nil || !changed {
		t.Fatalf("park failed setup = %v, %v", changed, err)
	}
	if outcome, err := st.RequeueRun(ctx, tenant, s9); err != nil || outcome.Status != "requeued" {
		t.Fatalf("requeue failed = %+v, %v", outcome, err)
	}
	s10 := newSession()
	enqueue(s10)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = $1 AND session_id = $2`, tenant, s10)
	if outcome, err := st.RequeueRun(ctx, tenant, s10); err != nil || outcome.Status != "pending" {
		t.Fatalf("requeue queued = %+v, %v", outcome, err)
	}
	if status := pgRunString(t, st,
		`SELECT status FROM runs WHERE tenant_id = $1 AND session_id = $2`, tenant, s10); status != RunQueued {
		t.Fatalf("queued row became %q", status)
	}
	s11 := newSession()
	enqueue(s11)
	claimSession(s11, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, s11, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish done setup = %q, %v", status, err)
	}
	if outcome, err := st.RequeueRun(ctx, tenant, s11); err != nil || outcome.Status != "done" {
		t.Fatalf("requeue done = %+v, %v", outcome, err)
	}
	if status := pgRunString(t, st,
		`SELECT status FROM runs WHERE tenant_id = $1 AND session_id = $2`, tenant, s11); status != RunDone {
		t.Fatalf("done run reopened to %q", status)
	}
	s12 := newSession()
	enqueue(s12)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'canceling' WHERE tenant_id = $1 AND session_id = $2`, tenant, s12)
	if outcome, err := st.RequeueRun(ctx, tenant, s12); err != nil || outcome.Status != "canceled" {
		t.Fatalf("requeue canceling = %+v, %v; must not reopen a canceling run", outcome, err)
	}

	// --- cancel -----------------------------------------------------------
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, uuid.New(), "x"); err != nil || cancelled || status != "" {
		t.Fatalf("cancel missing = %v, %q, %v", cancelled, status, err)
	}
	s13 := newSession()
	enqueue(s13)
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, s13, "  operator stop  "); err != nil || !cancelled || status != RunCanceled {
		t.Fatalf("cancel pending = %v, %q, %v", cancelled, status, err)
	}
	if lastError := pgRunString(t, st,
		`SELECT COALESCE(last_error, '') FROM runs WHERE tenant_id = $1 AND session_id = $2`, tenant, s13); lastError != "operator stop" {
		t.Fatalf("cancel reason = %q", lastError)
	}
	s14 := newSession()
	enqueue(s14)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = $1 AND session_id = $2`, tenant, s14)
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, s14, ""); err != nil || !cancelled || status != RunCanceled {
		t.Fatalf("cancel queued = %v, %q, %v", cancelled, status, err)
	}
	s15 := newSession()
	enqueue(s15)
	claimSession(s15, time.Minute)
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenant, s15, "stop"); err != nil || cancelled || status != RunRunning {
		t.Fatalf("cancel running = %v, %q, %v", cancelled, status, err)
	}

	// --- park -------------------------------------------------------------
	if changed, err := st.ParkRun(ctx, tenant, uuid.New(), "x"); err != nil || changed {
		t.Fatalf("park missing = %v, %v", changed, err)
	}
	s16 := newSession()
	enqueue(s16)
	if changed, err := st.ParkRun(ctx, tenant, s16, "manual review"); err != nil || !changed {
		t.Fatalf("park pending = %v, %v", changed, err)
	}
	if row, err := st.GetRun(ctx, tenant, s16); err != nil || row.Status != RunFailed || row.LastError != "manual review" || row.LeaseUntil != nil {
		t.Fatalf("parked row = %+v, %v", row, err)
	}
	s17 := newSession()
	enqueue(s17)
	claimSession(s17, time.Minute)
	if changed, err := st.ParkRun(ctx, tenant, s17, "must not kill"); err != nil || changed {
		t.Fatalf("park live = %v, %v", changed, err)
	}
	s18 := newSession()
	enqueue(s18)
	claimSession(s18, 20*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	if changed, err := st.ParkRun(ctx, tenant, s18, "crashed"); err != nil || !changed {
		t.Fatalf("park expired = %v, %v", changed, err)
	}

	// --- supervisor list --------------------------------------------------
	supPending := newSession()
	enqueue(supPending)
	supRunning := newSession()
	enqueue(supRunning)
	claimSession(supRunning, time.Minute)
	supFailed := newSession()
	enqueue(supFailed)
	if changed, err := st.ParkRun(ctx, tenant, supFailed, "recent"); err != nil || !changed {
		t.Fatal(err)
	}
	supOldFailed := newSession()
	enqueue(supOldFailed)
	if changed, err := st.ParkRun(ctx, tenant, supOldFailed, "old"); err != nil || !changed {
		t.Fatal(err)
	}
	pgRunExec(t, st,
		`UPDATE runs SET updated_at = now() - interval '48 hours' WHERE tenant_id = $1 AND session_id = $2`,
		tenant, supOldFailed)
	supDone := newSession()
	enqueue(supDone)
	claimSession(supDone, time.Minute)
	if status, err := st.FinishRun(ctx, tenant, supDone, 0, nil, 3, 1); err != nil || status != RunDone {
		t.Fatalf("finish supervisor done = %q, %v", status, err)
	}
	supQueued := newSession()
	enqueue(supQueued)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = $1 AND session_id = $2`, tenant, supQueued)

	runs, err := st.ListSupervisorRuns(ctx, 1000, nil)
	if err != nil {
		t.Fatalf("list supervisor runs: %v", err)
	}
	bySession := make(map[uuid.UUID]SupervisorRun, len(runs))
	for _, row := range runs {
		bySession[row.SessionID] = row
		if row.Status == RunDone || row.Status == RunQueued {
			t.Fatalf("supervisor list included terminal/queued row %+v", row)
		}
	}
	for _, session := range []uuid.UUID{supPending, supRunning, supFailed} {
		if _, ok := bySession[session]; !ok {
			t.Fatalf("supervisor list missed %s", session)
		}
	}
	for _, session := range []uuid.UUID{supOldFailed, supDone, supQueued} {
		if _, ok := bySession[session]; ok {
			t.Fatalf("supervisor list included %s", session)
		}
	}
	for i := 1; i < len(runs); i++ {
		if runs[i].UpdatedAt.Before(runs[i-1].UpdatedAt) {
			t.Fatalf("supervisor list not ordered at %d", i)
		}
		if runs[i].UpdatedAt.Equal(runs[i-1].UpdatedAt) {
			prev := runs[i-1].TenantID.String() + "/" + runs[i-1].SessionID.String()
			cur := runs[i].TenantID.String() + "/" + runs[i].SessionID.String()
			if cur <= prev {
				t.Fatalf("supervisor list tie-break not ordered at %d", i)
			}
		}
	}
	var paged []SupervisorRun
	var after *SupervisorCursor
	for {
		page, err := st.ListSupervisorRuns(ctx, 1, after)
		if err != nil {
			t.Fatalf("supervisor page: %v", err)
		}
		if len(page) == 0 {
			break
		}
		paged = append(paged, page[0])
		after = &SupervisorCursor{UpdatedAt: page[0].UpdatedAt, TenantID: page[0].TenantID, SessionID: page[0].SessionID}
		if len(paged) > 500 {
			t.Fatal("supervisor pagination did not terminate")
		}
	}
	if len(paged) != len(runs) {
		t.Fatalf("paged rows = %d, want %d", len(paged), len(runs))
	}
	for i := range paged {
		if paged[i].SessionID != runs[i].SessionID {
			t.Fatalf("pagination order at %d: %s, want %s", i, paged[i].SessionID, runs[i].SessionID)
		}
	}

	// --- tenant isolation -------------------------------------------------
	tenantB := uuid.New()
	if err := st.CreateTenant(ctx, tenantB, "pg-runs-b"); err != nil {
		t.Fatalf("create tenant B: %v", err)
	}
	if _, err := st.GetRun(ctx, tenantB, s1); !errors.Is(err, ErrNoRun) {
		t.Fatalf("foreign get = %v, want ErrNoRun", err)
	}
	if err := st.EnqueueRun(ctx, tenantB, s1); !errors.Is(err, ErrNoSession) {
		t.Fatalf("cross-tenant enqueue before session = %v, want ErrNoSession", err)
	}
	if err := st.CreateSession(ctx, tenantB, s1); err != nil {
		t.Fatalf("create tenant B session: %v", err)
	}
	enqueueTenantB := func() {
		t.Helper()
		if err := st.EnqueueRun(ctx, tenantB, s1); err != nil {
			t.Fatalf("enqueue tenant B: %v", err)
		}
	}
	enqueueTenantB()
	if row, err := st.GetRun(ctx, tenant, s1); err != nil || row.Status != RunDone {
		t.Fatalf("tenant A row changed by tenant B enqueue: %+v, %v", row, err)
	}
	if outcome, err := st.RequeueRun(ctx, tenantB, uuid.New()); err != nil || outcome.Status != "no_run" {
		t.Fatalf("foreign requeue = %+v, %v", outcome, err)
	}
	if _, err := st.FinishRun(ctx, tenantB, s2, 0, nil, 3, 1); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("foreign finish = %v, want ErrStaleRun", err)
	}
	if cancelled, status, err := st.CancelQueuedRun(ctx, tenantB, s1, "foreign"); err != nil || !cancelled || status != RunCanceled {
		t.Fatalf("tenant B cancel of its own row = %v, %q, %v", cancelled, status, err)
	}
	if row, err := st.GetRun(ctx, tenant, s1); err != nil || row.Status != RunDone {
		t.Fatalf("tenant A row changed by tenant B cancel: %+v, %v", row, err)
	}

	// --- enqueue upsert preserves live/queued state -----------------------
	upsertRunning := newSession()
	enqueue(upsertRunning)
	claimSession(upsertRunning, time.Minute)
	enqueue(upsertRunning)
	if row, err := st.GetRun(ctx, tenant, upsertRunning); err != nil || row.Status != RunRunning || row.Attempts != 1 {
		t.Fatalf("repair enqueue reset running row: %+v, %v", row, err)
	}
	upsertQueued := newSession()
	enqueue(upsertQueued)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'queued', queue_reason = 'session' WHERE tenant_id = $1 AND session_id = $2`, tenant, upsertQueued)
	enqueue(upsertQueued)
	if row, err := st.GetRun(ctx, tenant, upsertQueued); err != nil || row.Status != RunQueued {
		t.Fatalf("repair enqueue promoted queued row: %+v, %v", row, err)
	}
	upsertDone := newSession()
	enqueue(upsertDone)
	pgRunExec(t, st,
		`UPDATE runs SET status = 'done' WHERE tenant_id = $1 AND session_id = $2`, tenant, upsertDone)
	enqueue(upsertDone)
	if row, err := st.GetRun(ctx, tenant, upsertDone); err != nil || row.Status != RunPending {
		t.Fatalf("repair enqueue did not reopen a terminal row: %+v, %v", row, err)
	}
}
