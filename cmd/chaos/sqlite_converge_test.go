//go:build !windows

package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// openChaosSQLiteAudit opens an isolated SQLite control file through the same
// store.Open path cmd/runtime uses (so the tenant schema, guard triggers and
// tenant_meta pin are the production ones) and returns the audit reader over
// it. Tests can insert runs/events through the raw tenant file, exactly the
// table shape the chaos audit queries.
func openChaosSQLiteAudit(t *testing.T) (*store.Store, *sqliteAudit, string) {
	t.Helper()
	controlPath := filepath.Join(t.TempDir(), "chaos-conv-test.db")
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + controlPath,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	audit, err := openSQLiteAudit(context.Background(), "sqlite:"+controlPath)
	if err != nil {
		t.Fatalf("open sqlite audit: %v", err)
	}
	t.Cleanup(audit.Close)
	return st, audit, controlPath
}

func rawTenantDB(t *testing.T, controlPath string, tenant uuid.UUID) *sql.DB {
	t.Helper()
	path := filepath.Join(controlPath+".tenants", tenant.String()+".db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant db: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestSQLiteRunStateSessionFactsAndLatestRun exercises the production SQLite
// readers in converge.go against a real migrated tenant file: the five-subquery
// sessionFacts statement, the tenant-scoped latestRun, and the convergence
// predicate. Fakes alone cannot catch a column/table typo in this SQL.
func TestSQLiteRunStateSessionFactsAndLatestRun(t *testing.T) {
	st, audit, controlPath := openChaosSQLiteAudit(t)
	ctx := context.Background()
	tenant := uuid.New()
	otherTenant := uuid.New()
	session := uuid.New()
	now := time.Now().UTC().UnixMicro()

	for _, tt := range []struct {
		id   uuid.UUID
		name string
	}{
		{tenant, "chaos-conv-a"},
		{otherTenant, "chaos-conv-b"},
	} {
		if created, err := st.CreateTenantReport(ctx, tt.id, tt.name); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tt.name, created, err)
		}
		if err := st.CreateSession(ctx, tt.id, session); err != nil {
			t.Fatalf("create session in %s: %v", tt.name, err)
		}
	}

	// The same session id under a second tenant: sessionFacts/latestRun MUST
	// scope by tenant_id, not assume a globally unique session id.
	otherDB := rawTenantDB(t, controlPath, otherTenant)
	if _, err := otherDB.ExecContext(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
		 VALUES (?1, ?2, 99, 'user.message', '{"text":"other"}', ?3)`,
		otherTenant.String(), session.String(), now); err != nil {
		t.Fatalf("insert other tenant event: %v", err)
	}
	otherRun := uuid.New()
	if _, err := otherDB.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
		        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
		        updated_at, created_at)
		 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'done', ?2, 0, 99, 99, 99, 0, ?5, ?6)`,
		otherTenant.String(), otherRun.String(), session.String(), uuid.NewString(),
		now+int64(time.Hour/time.Microsecond), now+int64(time.Hour/time.Microsecond)); err != nil {
		t.Fatalf("insert other tenant run: %v", err)
	}

	db := rawTenantDB(t, controlPath, tenant)
	for _, ev := range []struct {
		seq     int64
		payload string
	}{
		{1, `{"text":"one"}`},
		{10, `{"text":"two"}`},
		{30, `{"text":"three"}`},
	} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
			 VALUES (?1, ?2, ?3, 'user.message', ?4, ?5)`,
			tenant.String(), session.String(), ev.seq, ev.payload, now); err != nil {
			t.Fatalf("insert event seq %d: %v", ev.seq, err)
		}
	}

	// Drain in progress: a queued run (with its queue row) and a running head,
	// both still carrying pending_input.
	queuedRun := uuid.New()
	runningRun := uuid.New()
	taskID := uuid.New()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status, queue_reason,
		        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input, queue_seq,
		        updated_at, created_at)
		 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'queued', 'session', ?2, 0, 11, 10, 10, 1, 1, ?5, ?6)`,
		tenant.String(), queuedRun.String(), session.String(), taskID.String(), now, now); err != nil {
		t.Fatalf("insert queued run: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO session_run_queue (tenant_id, session_id, seq, run_id, status, created_epoch, enqueued_at)
		 VALUES (?1, ?2, 1, ?3, 'queued', 0, ?4)`,
		tenant.String(), session.String(), queuedRun.String(), now); err != nil {
		t.Fatalf("insert queue row: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
		        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
		        updated_at, created_at)
		 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'running', ?2, 0, 11, 14, 13, 1, ?5, ?6)`,
		tenant.String(), runningRun.String(), session.String(), taskID.String(),
		now+int64(time.Second/time.Microsecond), now+int64(time.Second/time.Microsecond)); err != nil {
		t.Fatalf("insert running run: %v", err)
	}

	rs := sqliteRunState{audit: audit}
	facts, err := rs.sessionFacts(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("sessionFacts: %v", err)
	}
	want := convergenceFacts{NewestUserSeq: 30, ActiveRuns: 2, QueueRows: 1, LatestPending: true, LatestWatermark: 13}
	if facts != want {
		t.Fatalf("sessionFacts = %+v, want %+v", facts, want)
	}
	if facts.converged() {
		t.Fatal("a session with active runs, a queued row, and unread input must not converge")
	}
	wm, pending, err := rs.latestRun(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("latestRun: %v", err)
	}
	if wm != 13 || !pending {
		t.Fatalf("latestRun = (%d, %v), want (13, true) (tenant-scoped, newest updated_at)", wm, pending)
	}

	// Converge: promote the queue row, mark both runs done with no unread flag
	// and a watermark covering seq 30.
	if _, err := db.ExecContext(ctx,
		`UPDATE session_run_queue SET status = 'promoted', promoted_at = ?3 WHERE tenant_id = ?1 AND run_id = ?2`,
		tenant.String(), queuedRun.String(), now+2*int64(time.Second/time.Microsecond)); err != nil {
		t.Fatalf("promote queue row: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE runs SET status = 'done', queue_reason = NULL, pending_input = 0, read_watermark = 20, updated_at = ?3
		 WHERE tenant_id = ?1 AND run_id = ?2`,
		tenant.String(), queuedRun.String(), now+2*int64(time.Second/time.Microsecond)); err != nil {
		t.Fatalf("settle queued run: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE runs SET status = 'done', pending_input = 0, read_watermark = 30, cursor_seq = 30, updated_at = ?3
		 WHERE tenant_id = ?1 AND run_id = ?2`,
		tenant.String(), runningRun.String(), now+3*int64(time.Second/time.Microsecond)); err != nil {
		t.Fatalf("settle running run: %v", err)
	}

	facts, err = rs.sessionFacts(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("sessionFacts after converge: %v", err)
	}
	if !facts.converged() {
		t.Fatalf("sessionFacts after converge = %+v, want converged", facts)
	}
	if facts.LatestWatermark != 30 || facts.LatestPending {
		t.Fatalf("latest fields = wm %d pending %v, want 30/false", facts.LatestWatermark, facts.LatestPending)
	}
	// Tenant B's same-id session is untouched.
	otherFacts, err := rs.sessionFacts(ctx, otherTenant.String(), session.String())
	if err != nil {
		t.Fatalf("sessionFacts other tenant: %v", err)
	}
	if otherFacts.NewestUserSeq != 99 || !otherFacts.converged() {
		t.Fatalf("other tenant facts = %+v, want newest 99 and converged", otherFacts)
	}
}

// TestSQLiteRunStateTimeoutNamesSession proves waitForConvergence against the
// real SQLite readers: a session with a running run times out naming the
// session and its durable counters (activeRuns=1, pendingInput=true,
// readWatermark=5).
func TestSQLiteRunStateTimeoutNamesSession(t *testing.T) {
	st, audit, controlPath := openChaosSQLiteAudit(t)
	ctx := context.Background()
	tenant := uuid.New()
	session := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "chaos-timeout"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	db := rawTenantDB(t, controlPath, tenant)
	now := time.Now().UTC().UnixMicro()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
		 VALUES (?1, ?2, 7, 'user.message', '{"text":"x"}', ?3)`,
		tenant.String(), session.String(), now); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
		        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
		        updated_at, created_at)
		 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'running', ?2, 0, 7, 7, 5, 1, ?5, ?6)`,
		tenant.String(), uuid.NewString(), session.String(), uuid.NewString(), now, now); err != nil {
		t.Fatalf("insert run: %v", err)
	}

	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	h := &harness{states: sqliteRunState{audit: audit}}
	sessions := []*sessionState{{tenant: tenant.String(), session: session.String()}}
	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	converged, _, err := h.waitForConvergence(waitCtx, sessions)
	if converged || err == nil {
		t.Fatalf("converged=%v err=%v, want timeout failure", converged, err)
	}
	for _, want := range []string{shortID(session.String()), "activeRuns=1", "pendingInput=true", "readWatermark=5"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("timeout error %q missing %q", err, want)
		}
	}
}

// TestSQLiteRunStateRunReadState exercises the audit read path directly: the
// verify loop reads the read watermark and pending flag through runReadState.
func TestSQLiteRunStateRunReadState(t *testing.T) {
	st, audit, controlPath := openChaosSQLiteAudit(t)
	ctx := context.Background()
	tenant := uuid.New()
	session := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "chaos-readstate"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	db := rawTenantDB(t, controlPath, tenant)
	now := time.Now().UTC().UnixMicro()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
		        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
		        updated_at, created_at)
		 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'done', ?2, 0, 3, 3, 2, 1, ?5, ?6)`,
		tenant.String(), uuid.NewString(), session.String(), uuid.NewString(), now, now); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	wm, pending, err := audit.runReadState(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("runReadState: %v", err)
	}
	if wm != 2 || !pending {
		t.Fatalf("runReadState = (%d, %v), want (2, true)", wm, pending)
	}
}
