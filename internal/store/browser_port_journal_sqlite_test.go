//go:build sqlite

package store

// BrowserPort journal behavior on the SQLite tenant file (tenant schema v16):
// only unknown_outcome is written, the tenant guard isolates rows, the caller
// read requires the full trusted binding, purge is tenant + time, and the
// table has no column that could hold a page body, form value, blob ref or
// credential.

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
)

func sqliteJournalRow(tenantID, accountID, sessionID uuid.UUID, journalID string, createdAt, purgeAt time.Time) BrowserPortJournalRow {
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

func TestSQLiteBrowserPortJournalOnlyUnknownAndIsolation(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "journal.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, _ := mustCreateSQLiteScope(t, st)
	accountA := uuid.New()
	created := time.Now().UTC().Truncate(time.Microsecond)
	purge := created.Add(30 * 24 * time.Hour)
	row := sqliteJournalRow(tenantA, accountA, sessionA, "bpj_00000000000000000000000000000001", created, purge)

	if err := st.RecordBrowserPortJournal(ctx, row); err != nil {
		t.Fatalf("record journal: %v", err)
	}
	if err := st.RecordBrowserPortJournal(ctx, row); !errors.Is(err, ErrBrowserPortJournalExists) {
		t.Fatalf("duplicate record = %v, want ErrBrowserPortJournalExists", err)
	}
	ordinary := row
	ordinary.JournalID = "bpj_ordinary"
	ordinary.Outcome = "ok"
	if err := st.RecordBrowserPortJournal(ctx, ordinary); !errors.Is(err, ErrBrowserPortJournalOutcome) {
		t.Fatalf("ordinary outcome = %v, want ErrBrowserPortJournalOutcome", err)
	}
	badPurge := row
	badPurge.JournalID = "bpj_bad_purge"
	badPurge.PurgeAt = badPurge.CreatedAt
	if err := st.RecordBrowserPortJournal(ctx, badPurge); !errors.Is(err, ErrBrowserPortJournalInvalid) {
		t.Fatalf("purge_at <= created_at = %v, want ErrBrowserPortJournalInvalid", err)
	}

	stored, err := st.GetBrowserPortJournal(ctx, tenantA, row.JournalID)
	if err != nil {
		t.Fatalf("get journal: %v", err)
	}
	if stored.JournalID != row.JournalID || stored.Command != "click" ||
		stored.Outcome != BrowserPortJournalUnknownOutcome || stored.Phase != "dispatch" ||
		!stored.Attempted || stored.HTMLSHA256 != "html-hash" ||
		stored.ScreenshotSHA256 != "screenshot-hash" || stored.ReconciledAt != nil {
		t.Fatalf("stored journal = %+v", stored)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenantB, row.JournalID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("foreign tenant get = %v, want ErrBrowserPortJournalNotFound", err)
	}
	// The caller path is a raw tenant-file query, not the guarded transaction
	// used by writes; the tenant file itself must still hide the row.
	if _, err := st.GetBrowserPortJournalForCaller(ctx, tenantB, row.JournalID, "bot-a", accountA, sessionA, row.ToolCallID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("foreign tenant caller get = %v, want ErrBrowserPortJournalNotFound", err)
	}

	caller, err := st.GetBrowserPortJournalForCaller(ctx, tenantA, row.JournalID, "bot-a", accountA, sessionA, row.ToolCallID)
	if err != nil || caller.JournalID != row.JournalID {
		t.Fatalf("caller get = %+v err=%v", caller, err)
	}
	for _, mismatch := range []struct {
		name string
		args func() (string, uuid.UUID, uuid.UUID, string)
	}{
		{"bot", func() (string, uuid.UUID, uuid.UUID, string) {
			return "bot-b", accountA, sessionA, row.ToolCallID
		}},
		{"account", func() (string, uuid.UUID, uuid.UUID, string) {
			return "bot-a", uuid.New(), sessionA, row.ToolCallID
		}},
		{"session", func() (string, uuid.UUID, uuid.UUID, string) {
			return "bot-a", accountA, uuid.New(), row.ToolCallID
		}},
		{"toolCall", func() (string, uuid.UUID, uuid.UUID, string) {
			return "bot-a", accountA, sessionA, "call-other"
		}},
	} {
		botID, accountID, sessionID, toolCallID := mismatch.args()
		if _, err := st.GetBrowserPortJournalForCaller(ctx, tenantA, row.JournalID, botID, accountID, sessionID, toolCallID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
			t.Fatalf("%s mismatch = %v, want ErrBrowserPortJournalNotFound", mismatch.name, err)
		}
	}

	// The database tenant guard rejects a raw cross-tenant insert even inside a
	// correctly scoped transaction.
	err = st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO browser_port_journal
			 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
			  account_ref, profile_ref, command, outcome, created_at, purge_at)
			 VALUES ($1, 'bpj_foreign', 'req', 'bot-a', $2, $3, 'call', 'a', 'p',
			         'click', 'unknown_outcome', 1, 2)`,
			tenantB.String(), accountA.String(), sessionA.String())
		return err
	})
	requireGuardMismatch(t, "cross-tenant journal insert", err)

	// The table has exactly the safe columns; a page body, form value, blob ref,
	// cookie or credential has no place to live.
	var columns []string
	if err := st.TenantRead(ctx, tenantA, func(q TenantQuerier) error {
		rows, err := q.Query(ctx, `SELECT name FROM pragma_table_info('browser_port_journal') ORDER BY name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			columns = append(columns, name)
		}
		return rows.Err()
	}); err != nil {
		t.Fatalf("read journal columns: %v", err)
	}
	wantColumns := []string{
		"account_id", "account_ref", "attempted", "bot_id", "caller_id", "caller_kind",
		"command", "created_at", "download_sha256", "html_sha256", "journal_id", "lease_id",
		"outcome", "phase", "profile_ref", "purge_at", "reconciled_at", "reconciliation",
		"request_id", "screenshot_sha256", "session_id", "snapshot_sha256", "tenant_id",
		"text_sha256", "tool_call_id",
	}
	sort.Strings(wantColumns)
	if len(columns) != len(wantColumns) {
		t.Fatalf("journal columns = %v, want %v", columns, wantColumns)
	}
	for index := range wantColumns {
		if columns[index] != wantColumns[index] {
			t.Fatalf("journal columns = %v, want %v", columns, wantColumns)
		}
	}
}

func TestSQLiteBrowserPortJournalListReconcilePurge(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "journal-list.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	account := uuid.New()
	base := time.Now().UTC().Truncate(time.Microsecond)
	first := sqliteJournalRow(tenant, account, session, "bpj_00000000000000000000000000000011", base, base.Add(30*24*time.Hour))
	second := sqliteJournalRow(tenant, account, session, "bpj_00000000000000000000000000000012", base.Add(time.Hour), base.Add(31*24*time.Hour))
	for _, row := range []BrowserPortJournalRow{first, second} {
		if err := st.RecordBrowserPortJournal(ctx, row); err != nil {
			t.Fatalf("record %s: %v", row.JournalID, err)
		}
	}

	window, err := st.ListBrowserPortJournal(ctx, tenant, base.Add(-time.Minute), base.Add(30*time.Minute), 10)
	if err != nil || len(window) != 1 || window[0].JournalID != first.JournalID {
		t.Fatalf("first window = %+v err=%v", window, err)
	}
	window, err = st.ListBrowserPortJournal(ctx, tenant, base.Add(30*time.Minute), base.Add(2*time.Hour), 10)
	if err != nil || len(window) != 1 || window[0].JournalID != second.JournalID {
		t.Fatalf("second window = %+v err=%v", window, err)
	}
	window, err = st.ListBrowserPortJournal(ctx, tenant, time.Time{}, time.Time{}, 1)
	if err != nil || len(window) != 1 || window[0].JournalID != second.JournalID {
		t.Fatalf("limit=1 window = %+v err=%v", window, err)
	}
	if _, err := st.ListBrowserPortJournal(ctx, tenant, base.Add(time.Hour), base, 10); !errors.Is(err, ErrBrowserPortJournalInvalid) {
		t.Fatalf("inverted window = %v, want ErrBrowserPortJournalInvalid", err)
	}

	reconciled, err := st.ReconcileBrowserPortJournal(ctx, tenant, first.JournalID, "ok", base.Add(2*time.Hour))
	if err != nil || reconciled.Reconciliation != "ok" || reconciled.ReconciledAt == nil {
		t.Fatalf("reconcile = %+v err=%v", reconciled, err)
	}
	if _, err := st.ReconcileBrowserPortJournal(ctx, tenant, first.JournalID, "failed", base.Add(3*time.Hour)); !errors.Is(err, ErrBrowserPortJournalReconciled) {
		t.Fatalf("second reconcile = %v, want ErrBrowserPortJournalReconciled", err)
	}
	if _, err := st.ReconcileBrowserPortJournal(ctx, tenant, "bpj_missing", "ok", base); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("missing reconcile = %v, want ErrBrowserPortJournalNotFound", err)
	}
	if _, err := st.ReconcileBrowserPortJournal(ctx, tenant, second.JournalID, "bogus", base); !errors.Is(err, ErrBrowserPortJournalInvalid) {
		t.Fatalf("bogus reconciliation = %v, want ErrBrowserPortJournalInvalid", err)
	}

	deleted, err := st.PurgeBrowserPortJournal(ctx, tenant, first.PurgeAt.Add(-time.Second))
	if err != nil || deleted != 0 {
		t.Fatalf("early purge = %d err=%v, want 0", deleted, err)
	}
	deleted, err = st.PurgeBrowserPortJournal(ctx, tenant, first.PurgeAt)
	if err != nil || deleted != 1 {
		t.Fatalf("first purge = %d err=%v, want 1", deleted, err)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenant, first.JournalID); !errors.Is(err, ErrBrowserPortJournalNotFound) {
		t.Fatalf("purged row = %v, want ErrBrowserPortJournalNotFound", err)
	}
	if _, err := st.GetBrowserPortJournal(ctx, tenant, second.JournalID); err != nil {
		t.Fatalf("second row was purged early: %v", err)
	}
	deleted, err = st.PurgeBrowserPortJournal(ctx, tenant, second.PurgeAt)
	if err != nil || deleted != 1 {
		t.Fatalf("second purge = %d err=%v, want 1", deleted, err)
	}
}
