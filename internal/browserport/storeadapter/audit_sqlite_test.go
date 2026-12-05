//go:build sqlite

package storeadapter_test

// SQLite end-to-end audit persistence: the BrowserPort audit rows are
// auth_events rows (no parallel table), the existing bounded audit reads answer
// them tenant-scoped, and the detail carries identity/refs/outcome/hashes with
// no page content.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/browserport/storeadapter"
	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteBrowserPortAuditTenantIsolationAndOperatorRead(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "audit-control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "audit-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	auditor, err := browserport.NewAuditor(storeadapter.NewAuditor(st))
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}

	accountA := uuid.New()
	eventA := testAuditEvent(tenantA, accountA)
	if err := auditor.Record(ctx, eventA); err != nil {
		t.Fatalf("record tenant a: %v", err)
	}
	eventB := testAuditEvent(tenantB, uuid.New())
	eventB.RequestID = "req-b"
	eventB.Kind = browserport.AuditKindLease
	eventB.Operation = browserport.AuditOperationAcquire
	eventB.Command = ""
	eventB.Outcome = browserport.OutcomeOK
	eventB.ErrorCode = ""
	eventB.Phase = ""
	eventB.Attempted = false
	eventB.JournalID = ""
	if err := auditor.Record(ctx, eventB); err != nil {
		t.Fatalf("record tenant b: %v", err)
	}

	rows, err := st.ListAuthEvents(ctx, tenantA, store.AuthEventFilter{
		Kind: string(browserport.AuditKindCommand),
	}, 10)
	if err != nil {
		t.Fatalf("list tenant a: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("tenant a command rows = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].TenantID != tenantA || rows[0].Result != store.AuthResultFailed {
		t.Fatalf("row = %+v", rows[0])
	}
	if rows[0].AccountID == nil || *rows[0].AccountID != accountA {
		t.Fatalf("account column = %+v, want %s", rows[0].AccountID, accountA)
	}
	for key, want := range map[string]any{
		"operation": "click", "command": "click", "outcome": "unknown_outcome",
		"error_code": "unknown_outcome", "lease_id": "lease-1", "journal_id": "bpj_1",
		"request_id": "req-audit", "account_ref": "lens-acct:1",
		"profile_ref": "lens-profile:1", "bot_id": "bot-a",
	} {
		if got := rows[0].Detail[key]; got != want {
			t.Fatalf("detail[%q] = %#v, want %#v", key, got, want)
		}
	}
	raw, err := json.Marshal(rows[0].Detail)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"<html>", "hunter2", "Cookie", "Authorization"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("audit detail leaked %q: %s", forbidden, raw)
		}
	}

	// The tenant-scoped operator projection answers the same row and never a
	// foreign tenant's row.
	page, err := st.QueryAuditEvents(ctx, tenantA, store.AuditReadFilter{
		Kinds: []string{string(browserport.AuditKindCommand)},
		Query: "req-audit",
	})
	if err != nil {
		t.Fatalf("query tenant a: %v", err)
	}
	if len(page.Events) != 1 || page.Events[0].Kind != string(browserport.AuditKindCommand) {
		t.Fatalf("tenant a page = %+v", page)
	}
	foreign, err := st.QueryAuditEvents(ctx, tenantB, store.AuditReadFilter{
		Kinds: []string{string(browserport.AuditKindCommand)},
	})
	if err != nil {
		t.Fatalf("query tenant b: %v", err)
	}
	if len(foreign.Events) != 0 {
		t.Fatalf("tenant b saw tenant a rows: %+v", foreign.Events)
	}
	leaseRows, err := st.ListAuthEvents(ctx, tenantB, store.AuthEventFilter{
		Kind: string(browserport.AuditKindLease),
	}, 10)
	if err != nil || len(leaseRows) != 1 || leaseRows[0].Result != store.AuthResultOK {
		t.Fatalf("tenant b lease rows = %+v err=%v", leaseRows, err)
	}
}

func TestSQLiteBrowserPortAuditFailsClosed(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "audit-fail.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "audit-fail"); err != nil {
		t.Fatal(err)
	}
	auditor, _ := browserport.NewAuditor(storeadapter.NewAuditor(st))
	st.Close()
	if err := auditor.Record(ctx, testAuditEvent(tenant, uuid.New())); err == nil {
		t.Fatal("a closed store accepted an audit row")
	}
}

func TestSQLiteBrowserPortAuditRecordsJournalOperations(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "audit-journal.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	tenant := uuid.New()
	account := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "audit-journal"); err != nil {
		t.Fatal(err)
	}
	auditor, _ := browserport.NewAuditor(storeadapter.NewAuditor(st))
	event := testAuditEvent(tenant, account)
	event.Kind = browserport.AuditKindJournal
	event.Operation = browserport.AuditOperationRecord
	event.JournalID = "bpj_journal"
	event.RequestID = "req-journal"
	event.At = time.Now().UTC()
	if err := auditor.Record(ctx, event); err != nil {
		t.Fatalf("record journal audit: %v", err)
	}
	rows, err := st.ListAuthEvents(ctx, tenant, store.AuthEventFilter{
		Kind: string(browserport.AuditKindJournal),
	}, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("journal rows = %+v err=%v", rows, err)
	}
	if rows[0].Detail["journal_id"] != "bpj_journal" || rows[0].Detail["operation"] != "record" {
		t.Fatalf("journal detail = %+v", rows[0].Detail)
	}
}
