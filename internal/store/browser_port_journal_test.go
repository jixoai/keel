package store

// PostgreSQL behavior of the BrowserPort journal (change keel-browser-port,
// task 3.3). Runs only when KEEL_TEST_DSN names a database; the SQLite build's
// equivalent tests always run (browser_port_journal_sqlite_test.go).

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/pgadapter"
)

// TestBrowserPortJournalIsInReadinessContract pins the PostgreSQL readiness
// list: CheckReady must refuse a database that has not created the journal
// table. It needs no database, so it also runs in the default build.
func TestBrowserPortJournalIsInReadinessContract(t *testing.T) {
	for _, table := range requiredTables {
		if table == "browser_port_journal" {
			return
		}
	}
	t.Fatal("browser_port_journal is missing from requiredTables (readiness)")
}

func pgJournalRow(tenantID, accountID, sessionID uuid.UUID, journalID string, createdAt, purgeAt time.Time) BrowserPortJournalRow {
	return BrowserPortJournalRow{
		TenantID:         tenantID,
		JournalID:        journalID,
		RequestID:        "req-" + journalID,
		CallerKind:       "plugin",
		CallerID:         "lens",
		BotID:            "bot-a",
		AccountID:        accountID,
		SessionID:        sessionID,
		ToolCallID:       "call-" + journalID,
		AccountRef:       "lens-acct:1",
		ProfileRef:       "lens-profile:1",
		LeaseID:          "lease-1",
		Command:          "click",
		Outcome:          BrowserPortJournalUnknownOutcome,
		Phase:            "dispatch",
		Attempted:        true,
		HTMLSHA256:       "html-hash",
		TextSHA256:       "text-hash",
		SnapshotSHA256:   "snapshot-hash",
		ScreenshotSHA256: "screenshot-hash",
		DownloadSHA256:   "download-hash",
		CreatedAt:        createdAt,
		PurgeAt:          purgeAt,
	}
}

func TestPGBrowserPortJournalSchemaAndReads(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "journal-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = st.PoolForTest().Exec(context.Background(),
			`DELETE FROM browser_port_journal WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
	})

	var exists bool
	if err := st.PoolForTest().QueryRow(ctx,
		`SELECT to_regclass('browser_port_journal') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		t.Fatalf("browser_port_journal exists=%v err=%v", exists, err)
	}
	registered := false
	for _, table := range rlsTenantTables {
		if table == "browser_port_journal" {
			registered = true
		}
	}
	if !registered {
		t.Fatal("browser_port_journal is missing from rlsTenantTables")
	}
	if st.RLSEnabled() {
		var enabled, forced bool
		var policies int
		if err := st.PoolForTest().QueryRow(ctx,
			`SELECT c.relrowsecurity, c.relforcerowsecurity,
			        (SELECT count(*) FROM pg_policy p
			          WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')
			   FROM pg_class c
			  WHERE c.oid = to_regclass('browser_port_journal')`).Scan(&enabled, &forced, &policies); err != nil {
			t.Fatal(err)
		}
		if !enabled || !forced || policies != 1 {
			t.Fatalf("browser_port_journal rls enabled=%v forced=%v policies=%d", enabled, forced, policies)
		}
	}

	// The table has exactly the safe columns; a page body, form value, blob ref,
	// cookie or credential has no place to live.
	rows, err := st.PoolForTest().Query(ctx,
		`SELECT column_name FROM information_schema.columns
		  WHERE table_schema = current_schema() AND table_name = 'browser_port_journal'`)
	if err != nil {
		t.Fatal(err)
	}
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		columns = append(columns, name)
	}
	rows.Close()
	wantColumns := []string{
		"account_id", "account_ref", "attempted", "bot_id", "caller_id", "caller_kind",
		"command", "created_at", "download_sha256", "html_sha256", "journal_id", "lease_id",
		"outcome", "phase", "profile_ref", "purge_at", "reconciled_at", "reconciliation",
		"request_id", "screenshot_sha256", "session_id", "snapshot_sha256", "tenant_id",
		"text_sha256", "tool_call_id",
	}
	sort.Strings(wantColumns)
	sort.Strings(columns)
	if len(columns) != len(wantColumns) {
		t.Fatalf("journal columns = %v, want %v", columns, wantColumns)
	}
	for index := range wantColumns {
		if columns[index] != wantColumns[index] {
			t.Fatalf("journal columns = %v, want %v", columns, wantColumns)
		}
	}

	accountA, sessionA := uuid.New(), uuid.New()
	base := time.Now().UTC().Truncate(time.Microsecond)
	first := pgJournalRow(tenantA, accountA, sessionA, "bpj_pg00000000000000000000000000001", base, base.Add(30*24*time.Hour))
	second := pgJournalRow(tenantA, accountA, sessionA, "bpj_pg00000000000000000000000000002", base.Add(time.Hour), base.Add(31*24*time.Hour))
	if err := st.RecordBrowserPortJournal(ctx, first); err != nil {
		t.Fatalf("record first: %v", err)
	}
	if err := st.RecordBrowserPortJournal(ctx, second); err != nil {
		t.Fatalf("record second: %v", err)
	}
	if err := st.RecordBrowserPortJournal(ctx, first); !errors.Is(err, ErrBrowserPortJournalExists) {
		t.Fatalf("duplicate = %v, want ErrBrowserPortJournalExists", err)
	}
	ordinary := first
	ordinary.JournalID = "bpj_pg_ordinary"
	ordinary.Outcome = "ok"
	if err := st.RecordBrowserPortJournal(ctx, ordinary); !errors.Is(err, ErrBrowserPortJournalOutcome) {
		t.Fatalf("ordinary = %v, want ErrBrowserPortJournalOutcome", err)
	}
	// The database CHECK is the second line of defence: a raw insert that
	// bypasses the Go validation must still be refused.
	if _, err := st.PoolForTest().Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
		  account_ref, profile_ref, command, outcome, created_at, purge_at)
		 VALUES ($1, 'bpj_pg_raw_ordinary', 'req-raw', 'bot-a', $2, $3, 'call-raw',
		         'a', 'p', 'click', 'ok', now(), now() + interval '30 days')`,
		tenantA, accountA, sessionA); err == nil {
		t.Fatal("the database accepted a raw ordinary ok outcome")
	} else if state := pgadapter.SQLState(err); state != "23514" {
		t.Fatalf("raw ordinary outcome = %v (SQLSTATE %s), want a CHECK violation (23514)", err, state)
	}

	stored, err := st.GetBrowserPortJournal(ctx, tenantA, first.JournalID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Command != "click" || stored.Outcome != BrowserPortJournalUnknownOutcome ||
		stored.Phase != "dispatch" || !stored.Attempted ||
		stored.HTMLSHA256 != "html-hash" || stored.DownloadSHA256 != "download-hash" {
		t.Fatalf("stored = %+v", stored)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenantB, first.JournalID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("foreign tenant get = %v, want ErrBrowserPortJournalNotFound", err)
	}
	// The caller read uses the operator pool with the RLS bypass marker, so the
	// explicit tenant predicate is the only isolation here; RLS does not
	// backstop this path.
	if _, err := st.GetBrowserPortJournalForCaller(ctx, tenantB, first.JournalID, "bot-a", accountA, sessionA, first.ToolCallID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("foreign tenant caller get = %v, want ErrBrowserPortJournalNotFound", err)
	}
	if caller, err := st.GetBrowserPortJournalForCaller(ctx, tenantA, first.JournalID, "bot-a", accountA, sessionA, first.ToolCallID); err != nil || caller.JournalID != first.JournalID {
		t.Fatalf("caller get = %+v err=%v", caller, err)
	}
	for _, mismatch := range []struct {
		name string
		bot  string
		acct uuid.UUID
		sess uuid.UUID
		call string
	}{
		{"bot", "bot-b", accountA, sessionA, first.ToolCallID},
		{"account", "bot-a", uuid.New(), sessionA, first.ToolCallID},
		{"session", "bot-a", accountA, uuid.New(), first.ToolCallID},
		{"toolCall", "bot-a", accountA, sessionA, "call-other"},
	} {
		if _, err := st.GetBrowserPortJournalForCaller(ctx, tenantA, first.JournalID, mismatch.bot, mismatch.acct, mismatch.sess, mismatch.call); !errors.Is(err, ErrBrowserPortJournalNotFound) {
			t.Fatalf("%s mismatch = %v, want ErrBrowserPortJournalNotFound", mismatch.name, err)
		}
	}

	window, err := st.ListBrowserPortJournal(ctx, tenantA, base.Add(-time.Minute), base.Add(30*time.Minute), 10)
	if err != nil || len(window) != 1 || window[0].JournalID != first.JournalID {
		t.Fatalf("first window = %+v err=%v", window, err)
	}
	window, err = st.ListBrowserPortJournal(ctx, tenantA, base.Add(30*time.Minute), base.Add(2*time.Hour), 10)
	if err != nil || len(window) != 1 || window[0].JournalID != second.JournalID {
		t.Fatalf("second window = %+v err=%v", window, err)
	}
	window, err = st.ListBrowserPortJournal(ctx, tenantA, time.Time{}, time.Time{}, 1)
	if err != nil || len(window) != 1 || window[0].JournalID != second.JournalID {
		t.Fatalf("limit window = %+v err=%v", window, err)
	}

	reconciled, err := st.ReconcileBrowserPortJournal(ctx, tenantA, first.JournalID, "ok", base.Add(2*time.Hour))
	if err != nil || reconciled.Reconciliation != "ok" || reconciled.ReconciledAt == nil {
		t.Fatalf("reconcile = %+v err=%v", reconciled, err)
	}
	if _, err := st.ReconcileBrowserPortJournal(ctx, tenantA, first.JournalID, "failed", base.Add(3*time.Hour)); !errors.Is(err, ErrBrowserPortJournalReconciled) {
		t.Fatalf("second reconcile = %v, want ErrBrowserPortJournalReconciled", err)
	}
	if _, err := st.ReconcileBrowserPortJournal(ctx, tenantA, second.JournalID, "bogus", base); !errors.Is(err, ErrBrowserPortJournalInvalid) {
		t.Fatalf("bogus reconciliation = %v, want ErrBrowserPortJournalInvalid", err)
	}

	deleted, err := st.PurgeBrowserPortJournal(ctx, tenantA, first.PurgeAt.Add(-time.Second))
	if err != nil || deleted != 0 {
		t.Fatalf("early purge = %d err=%v", deleted, err)
	}
	if deleted, err := st.PurgeBrowserPortJournal(ctx, tenantB, second.PurgeAt.Add(time.Hour)); err != nil || deleted != 0 {
		t.Fatalf("foreign tenant purge = %d err=%v, want 0", deleted, err)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenantA, first.JournalID); err != nil {
		t.Fatalf("foreign purge removed the row: %v", err)
	}
	deleted, err = st.PurgeBrowserPortJournal(ctx, tenantA, first.PurgeAt)
	if err != nil || deleted != 1 {
		t.Fatalf("purge first = %d err=%v", deleted, err)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenantA, second.JournalID); err != nil {
		t.Fatalf("second row was purged early: %v", err)
	}
}

func TestPGBrowserPortJournalRLSIsolation(t *testing.T) {
	st := tenancyStore(t)
	if !st.RLSEnabled() {
		t.Skip("RLS is disabled for this store (KEEL_TEST_DSN cluster cannot create roles)")
	}
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "journal-rls-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = st.PoolForTest().Exec(context.Background(),
			`DELETE FROM browser_port_journal WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
	})
	base := time.Now().UTC().Truncate(time.Microsecond)
	account, session := uuid.New(), uuid.New()
	rowA := pgJournalRow(tenantA, account, session, "bpj_rls0000000000000000000000000001", base, base.Add(30*24*time.Hour))
	rowB := pgJournalRow(tenantB, account, session, "bpj_rls0000000000000000000000000002", base, base.Add(30*24*time.Hour))
	if err := st.RecordBrowserPortJournal(ctx, rowA); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordBrowserPortJournal(ctx, rowB); err != nil {
		t.Fatal(err)
	}

	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM browser_port_journal`).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			t.Fatalf("tenant A sees %d journal rows, want 1", count)
		}
		return nil
	}); err != nil {
		t.Fatalf("tenant A scope: %v", err)
	}

	err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO browser_port_journal
			 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
			  account_ref, profile_ref, command, outcome, created_at, purge_at)
			 VALUES ($1, 'bpj_rls_foreign', 'req', 'bot-a', $2, $3, 'call', 'a', 'p',
			         'click', 'unknown_outcome', now(), now() + interval '30 days')`,
			tenantB, account, session)
		return err
	})
	if err == nil {
		t.Fatal("a cross-tenant journal insert was accepted under RLS")
	}
}
