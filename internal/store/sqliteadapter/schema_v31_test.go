package sqliteadapter

// Tenant schema v31 introduces immutable Runs / RunAttempts, the session queue,
// stop epochs/batches/cancels and the action ledger, and migrates legacy
// per-session runs rows: done/failed keep their status, in-flight rows become
// terminal canceled, task cards are reused or minted once per session, and
// migrated top-level sessions must keep lineage_root_run_id NULL (a later
// top-level turn is not a child of the migrated Run).

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestTenantSchemaUpgradesFromV30ToV31(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 30, "v30.db")
	ctx := context.Background()

	const (
		run1ID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		session2  = "00000000-0000-0000-0000-0000000002a0"
		childCard = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
		run2ID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	)
	now := time.Now().UTC().UnixMicro()

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, pending_input,
		                   queue_seq, created_at, updated_at)
		 VALUES (?1, ?2, 'done', 2, 4, 1, 7, ?3, ?3)`,
		tenantID, sessionID, now); err != nil {
		t.Fatalf("seed legacy run 1: %v", err)
	}
	// Second legacy session already has a (child-origin) card: v31 must reuse it
	// as active_task_id and must NOT mint a second initial card or event.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES (?1, ?2, 5)`,
		tenantID, session2); err != nil {
		t.Fatalf("seed legacy session 2: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, parent_task_id, title, status, origin)
		 VALUES (?1, ?2, ?3, ?4, 'Child work', 'open', 'tool')`,
		tenantID, session2, childCard, "cccccccc-cccc-4ccc-8ccc-ccccccccccc0"); err != nil {
		t.Fatalf("seed legacy child card: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, pending_input,
		                   created_at, updated_at)
		 VALUES (?1, ?2, 'running', 1, 0, 0, ?3, ?3)`,
		tenantID, session2, now); err != nil {
		t.Fatalf("seed legacy run 2: %v", err)
	}
	_ = raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v30 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v31 upgrade: %v", err)
	}

	// Session 1 had no card: one initial card + one task.created ledger event
	// (and task_events projection) are materialized; lineage_root stays NULL for
	// a migrated top-level session (not the migrated Run root).
	var (
		activeTask, lineage sql.NullString
		lastRun             sql.NullString
		nextSeq             int64
	)
	if err := db.QueryRow(ctx,
		`SELECT active_task_id, lineage_root_run_id, last_run_id, next_seq
		   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).Scan(&activeTask, &lineage, &lastRun, &nextSeq); err != nil {
		t.Fatalf("read migrated session 1: %v", err)
	}
	if !activeTask.Valid || activeTask.String == "" || activeTask.String == sessionID {
		t.Fatalf("session1 active_task_id = %v, want a minted card id", activeTask)
	}
	if lineage.Valid {
		t.Fatalf("session1 lineage_root_run_id = %q, want NULL for a migrated top-level session", lineage.String)
	}
	if !lastRun.Valid || lastRun.String == "" {
		t.Fatalf("session1 last_run_id = %v, want migrated run id", lastRun)
	}
	if nextSeq != 3 {
		t.Fatalf("session1 next_seq = %d, want 3 after task.created allocation", nextSeq)
	}
	var cards, taskEvents, ledgerEvents int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM task_cards WHERE tenant_id=?1 AND session_id=?2`, tenantID, sessionID).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM task_events WHERE tenant_id=?1 AND session_id=?2 AND kind='task.created'`, tenantID, sessionID).Scan(&taskEvents); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM events WHERE tenant_id=?1 AND session_id=?2 AND kind='task.created'`, tenantID, sessionID).Scan(&ledgerEvents); err != nil {
		t.Fatal(err)
	}
	if cards != 1 || taskEvents != 1 || ledgerEvents != 1 {
		t.Fatalf("session1 cards/task_events/events = %d/%d/%d, want 1/1/1", cards, taskEvents, ledgerEvents)
	}
	// P3-1: the migration-minted card carries the same nonzero seq as its
	// task.created ledger event and task_events projection (rebuild parity).
	var cardCreatedSeq, cardUpdatedSeq, cardClosedSeq, ledgerSeq, projectionSeq int64
	if err := db.QueryRow(ctx,
		`SELECT c.created_seq, c.updated_seq, c.closed_seq, e.seq, te.seq
		   FROM task_cards c
		   JOIN events e ON e.tenant_id = c.tenant_id AND e.session_id = c.session_id
		                AND e.kind = 'task.created'
		   JOIN task_events te ON te.tenant_id = c.tenant_id AND te.session_id = c.session_id
		                      AND te.kind = 'task.created' AND te.task_id = c.task_id
		  WHERE c.tenant_id = ?1 AND c.session_id = ?2 AND c.task_id = ?3`,
		tenantID, sessionID, activeTask.String).
		Scan(&cardCreatedSeq, &cardUpdatedSeq, &cardClosedSeq, &ledgerSeq, &projectionSeq); err != nil {
		t.Fatalf("read migration card/event seqs: %v", err)
	}
	if cardCreatedSeq == 0 || cardCreatedSeq != ledgerSeq || cardUpdatedSeq != ledgerSeq ||
		cardClosedSeq != 0 || projectionSeq != ledgerSeq {
		t.Fatalf("migration card seqs created=%d updated=%d closed=%d ledger=%d projection=%d, want equal nonzero created/updated/ledger/projection",
			cardCreatedSeq, cardUpdatedSeq, cardClosedSeq, ledgerSeq, projectionSeq)
	}

	// Session 2 reused its legacy child card; no second card/event was minted,
	// and its legacy running Run became terminal canceled.
	var active2 sql.NullString
	if err := db.QueryRow(ctx,
		`SELECT active_task_id FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, session2).Scan(&active2); err != nil {
		t.Fatal(err)
	}
	if !active2.Valid || active2.String != childCard {
		t.Fatalf("session2 active_task_id = %v, want reused child card %s", active2, childCard)
	}
	var cards2, taskEvents2 int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM task_cards WHERE tenant_id=?1 AND session_id=?2`, tenantID, session2).Scan(&cards2); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM task_events WHERE tenant_id=?1 AND session_id=?2 AND kind='task.created'`, tenantID, session2).Scan(&taskEvents2); err != nil {
		t.Fatal(err)
	}
	if cards2 != 1 || taskEvents2 != 0 {
		t.Fatalf("session2 cards/task_events = %d/%d, want 1/0 (reuse existing child card)", cards2, taskEvents2)
	}
	var status2, kind2 string
	var root2 string
	if err := db.QueryRow(ctx,
		`SELECT status, kind, root_run_id FROM runs WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, session2).Scan(&status2, &kind2, &root2); err != nil {
		t.Fatal(err)
	}
	if status2 != "canceled" || kind2 != "migration" || root2 == "" {
		t.Fatalf("migrated run2 = status %q kind %q root %q, want canceled/migration/self-root", status2, kind2, root2)
	}
	var nextSeq2 int64
	if err := db.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, session2).Scan(&nextSeq2); err != nil {
		t.Fatal(err)
	}
	if nextSeq2 != 6 {
		t.Fatalf("session2 next_seq = %d, want 6 after run.canceled allocation", nextSeq2)
	}
	var canceledRunID, statusBefore, statusAfter, outcome, dedupe string
	var attemptPresent bool
	if err := db.QueryRow(ctx,
		`SELECT json_extract(payload, '$.runId'), json_extract(payload, '$.statusBefore'),
		        json_extract(payload, '$.statusAfter'), json_extract(payload, '$.outcome'),
		        dedupe_key, json_type(payload, '$.attemptId') IS NOT NULL
		   FROM events WHERE tenant_id=?1 AND session_id=?2 AND kind='run.canceled'`,
		tenantID, session2).Scan(&canceledRunID, &statusBefore, &statusAfter, &outcome, &dedupe, &attemptPresent); err != nil {
		t.Fatalf("migrated run.canceled event: %v", err)
	}
	if canceledRunID != root2 || statusBefore != "running" || statusAfter != "canceled" ||
		outcome != "migration" || dedupe != "run-canceled:"+root2 || attemptPresent {
		t.Fatalf("migrated run.canceled payload = run %q (root %q) before %q after %q outcome %q dedupe %q attemptPresent %v",
			canceledRunID, root2, statusBefore, statusAfter, outcome, dedupe, attemptPresent)
	}
	if n := lcCountSQLiteEvents(t, db, tenantID, sessionID, "run.canceled"); n != 0 {
		t.Fatalf("done migration row wrote %d run.canceled events, want 0", n)
	}
	if run1, run2 := run1ID, run2ID; run1 == "" || run2 == "" {
		t.Fatal("unused fixture ids")
	}
}

func lcCountSQLiteEvents(t *testing.T, db *DB, tenantID, sessionID, kind string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(),
		`SELECT count(*) FROM events WHERE tenant_id=?1 AND session_id=?2 AND kind=?3`,
		tenantID, sessionID, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTenantReadinessRejectsMissingLifecycleColumn(t *testing.T) {
	path, tenantID, _ := writeTenantAtVersion(t, 31, "v31-ready.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v31 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("complete v31 file not ready: %v", err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "ALTER TABLE run_attempts DROP COLUMN loadout_revision"); err != nil {
		raw.Close()
		t.Fatalf("drop lifecycle column: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	err = db.CheckReady(ctx)
	if err == nil {
		t.Fatal("tenant file missing run_attempts.loadout_revision reported ready")
	}
	if !strings.Contains(err.Error(), "run_attempts.loadout_revision") {
		t.Fatalf("readiness error = %v, want missing column named", err)
	}
	report := db.ProbeReady(ctx)
	if report.State != ReadyMigration {
		t.Fatalf("readiness state = %q err = %v, want migration", report.State, report.Err)
	}
}
