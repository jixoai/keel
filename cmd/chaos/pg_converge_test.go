//go:build !windows

package main

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jixoai/keel/internal/store"
)

// openChaosPGStore opens an isolated PostgreSQL database for the chaos
// convergence SQL test, migrating it through store.Open (the same schema and
// RLS the runtime runs). It skips when KEEL_TEST_DSN is unset, matching the
// rest of the PostgreSQL suite.
func openChaosPGStore(t *testing.T) *store.Store {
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
	name := "keel_chaos_conv_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	var st *store.Store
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
	st, err = store.Open(ctx, store.Config{DSN: parsed.String()})
	if err != nil {
		t.Fatalf("open isolated store: %v", err)
	}
	return st
}

// TestPGRunStateSessionFactsAndLatestRun exercises the production PostgreSQL
// readers in converge.go against a real migrated schema: the five-subquery
// sessionFacts statement, the tenant-scoped latestRun, and the convergence
// predicate. Fakes alone cannot catch a column/table typo in this SQL.
func TestPGRunStateSessionFactsAndLatestRun(t *testing.T) {
	st := openChaosPGStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	otherTenant := uuid.New()
	session := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "chaos-conv-a"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateTenant(ctx, otherTenant, "chaos-conv-b"); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	// The same session id under a second tenant: sessionFacts/latestRun MUST
	// scope by tenant_id, not assume a globally unique session id.
	if err := st.CreateSession(ctx, otherTenant, session); err != nil {
		t.Fatalf("create other tenant session: %v", err)
	}
	pool := st.PoolForTest()
	if pool == nil {
		t.Fatal("PoolForTest returned nil")
	}

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	now := time.Now().UTC()

	// Other tenant's session: newest input 99 and a settled run at watermark 99
	// with a newer updated_at, so a missing tenant filter would pick it up.
	exec(`INSERT INTO events (tenant_id, session_id, seq, kind, payload) VALUES ($1,$2,99,'user.message','{"text":"other"}')`, otherTenant, session)
	otherRun := uuid.New()
	exec(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status, root_run_id, created_epoch,
	        start_seq, cursor_seq, read_watermark, pending_input, updated_at, created_at)
	      VALUES ($1,$2,$3,$4,'user_turn','done',$2,0,99,99,99,false,$5,$6)`,
		otherTenant, otherRun, session, uuid.New(), now.Add(time.Hour), now.Add(time.Hour))

	// Tenant A session: three user.message events up to seq 30.
	exec(`INSERT INTO events (tenant_id, session_id, seq, kind, payload) VALUES
	      ($1,$2,1,'user.message','{"text":"one"}'),
	      ($1,$2,10,'user.message','{"text":"two"}'),
	      ($1,$2,30,'user.message','{"text":"three"}')`, tenant, session)

	// Drain in progress: a queued run (with its queue row) and a running head,
	// both still carrying pending_input.
	queuedRun := uuid.New()
	runningRun := uuid.New()
	taskID := uuid.New()
	exec(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status, queue_reason,
	        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input, queue_seq, updated_at, created_at)
	      VALUES ($1,$2,$3,$4,'user_turn','queued','session',$2,0,11,10,10,true,1,$5,$6)`,
		tenant, queuedRun, session, taskID, now, now)
	exec(`INSERT INTO session_run_queue (tenant_id, session_id, seq, run_id, status, created_epoch)
	      VALUES ($1,$2,1,$3,'queued',0)`, tenant, session, queuedRun)
	exec(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
	        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input, updated_at, created_at)
	      VALUES ($1,$2,$3,$4,'user_turn','running',$2,0,11,14,13,true,$5,$6)`,
		tenant, runningRun, session, taskID, now.Add(time.Second), now.Add(time.Second))

	pg := pgRunState{pool: pool}
	facts, err := pg.sessionFacts(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("sessionFacts: %v", err)
	}
	want := convergenceFacts{NewestUserSeq: 30, ActiveRuns: 2, QueueRows: 1, LatestPending: true, LatestWatermark: 13}
	if facts.NewestUserSeq != want.NewestUserSeq || facts.ActiveRuns != want.ActiveRuns ||
		facts.QueueRows != want.QueueRows || facts.LatestPending != want.LatestPending ||
		facts.LatestWatermark != want.LatestWatermark {
		t.Fatalf("sessionFacts = %+v, want %+v", facts, want)
	}
	if facts.converged() {
		t.Fatal("a session with active runs, a queued row, and unread input must not converge")
	}
	wm, pending, err := pg.latestRun(ctx, tenant.String(), session.String())
	if err != nil {
		t.Fatalf("latestRun: %v", err)
	}
	if wm != 13 || !pending {
		t.Fatalf("latestRun = (%d, %v), want (13, true) (tenant-scoped, newest updated_at)", wm, pending)
	}

	// Converge: promote/clear the queue row, mark both runs done with no unread
	// flag and a watermark covering seq 30.
	exec(`UPDATE session_run_queue SET status = 'promoted', promoted_at = now() WHERE tenant_id=$1 AND run_id=$2`, tenant, queuedRun)
	exec(`UPDATE runs SET status='done', queue_reason=NULL, pending_input=false, read_watermark=20, updated_at=$3 WHERE tenant_id=$1 AND run_id=$2`, tenant, queuedRun, now.Add(2*time.Second))
	exec(`UPDATE runs SET status='done', pending_input=false, read_watermark=30, cursor_seq=30, updated_at=$3 WHERE tenant_id=$1 AND run_id=$2`, tenant, runningRun, now.Add(3*time.Second))

	facts, err = pg.sessionFacts(ctx, tenant.String(), session.String())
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
	otherFacts, err := pg.sessionFacts(ctx, otherTenant.String(), session.String())
	if err != nil {
		t.Fatalf("sessionFacts other tenant: %v", err)
	}
	if otherFacts.NewestUserSeq != 99 || !otherFacts.converged() {
		t.Fatalf("other tenant facts = %+v, want newest 99 and converged", otherFacts)
	}
}

// TestPGRunStateTimeoutNamesSession proves waitForConvergence against the real
// PostgreSQL readers: a session with a running run times out naming the session
// and its durable counters (activeRuns=1, pendingInput=true, readWatermark).
func TestPGRunStateTimeoutNamesSession(t *testing.T) {
	st := openChaosPGStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	session := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "chaos-timeout"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	pool := st.PoolForTest()
	if pool == nil {
		t.Fatal("PoolForTest returned nil")
	}
	now := time.Now().UTC()
	if _, err := pool.Exec(ctx, `INSERT INTO events (tenant_id, session_id, seq, kind, payload) VALUES ($1,$2,7,'user.message','{"text":"x"}')`, tenant, session); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
	        root_run_id, created_epoch, start_seq, cursor_seq, read_watermark, pending_input, updated_at, created_at)
	      VALUES ($1,$2,$3,$4,'user_turn','running',$2,0,7,7,5,true,$5,$6)`,
		tenant, uuid.New(), session, uuid.New(), now, now); err != nil {
		t.Fatalf("insert run: %v", err)
	}

	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	h := &harness{states: pgRunState{pool: pool}}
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
