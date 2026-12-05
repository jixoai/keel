package browserport

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func newAuditedJournal(t *testing.T) (*Journal, *fakeJournalStore, *MemoryAudit) {
	t.Helper()
	store := newFakeJournalStore()
	auditStore := NewMemoryAudit()
	auditor, err := NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal, err := NewJournal(store, 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	journal.SetAuditor(auditor)
	return journal, store, auditStore
}

func TestJournalAuditsRecordReadReconcilePurge(t *testing.T) {
	journal, store, auditStore := newAuditedJournal(t)
	ctx := context.Background()
	invocation := testInvocation()
	request := Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandClick, LeaseID: "lease-1",
	}
	entry, err := journal.RecordUnknown(ctx, invocation, "req-1", request, Result{
		Outcome: OutcomeUnknownOutcome, Attempted: true,
		Timeout: &TimeoutDetail{Phase: TimeoutDispatch, Attempted: true},
		Evidence: Evidence{
			HTMLSha256: strings.Repeat("a", 64), TextSha256: strings.Repeat("b", 64),
		},
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	if _, err := journal.ForCaller(ctx, invocation, entry.JournalID); err != nil {
		t.Fatalf("caller read: %v", err)
	}
	if _, err := journal.ForOperator(ctx, invocation.TenantID, entry.JournalID); err != nil {
		t.Fatalf("operator read: %v", err)
	}
	if _, err := journal.ListForOperator(ctx, invocation.TenantID, time.Time{}, time.Time{}, 10); err != nil {
		t.Fatalf("operator list: %v", err)
	}
	if _, err := journal.Reconcile(ctx, invocation.TenantID, entry.JournalID, ReconciliationOK); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Make the recorded row purgeable and exercise the purge path.
	key := journalKey(invocation.TenantID, entry.JournalID)
	purgedEntry := store.entries[key]
	purgedEntry.PurgeAt = time.Now().UTC().Add(-time.Hour)
	store.entries[key] = purgedEntry
	if deleted, err := journal.PurgeExpired(ctx, invocation.TenantID); err != nil || deleted != 1 {
		t.Fatalf("purge = %d err=%v", deleted, err)
	}

	events := auditStore.Events()
	find := func(match func(AuditEvent) bool) *AuditEvent {
		for index := range events {
			if match(events[index]) {
				return &events[index]
			}
		}
		return nil
	}
	record := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRecord
	})
	if record == nil || record.JournalID != entry.JournalID || record.RequestID != "req-1" ||
		record.Command != CommandClick || record.Outcome != OutcomeUnknownOutcome ||
		record.Phase != TimeoutDispatch || !record.Attempted ||
		record.HTMLSHA256 != strings.Repeat("a", 64) || record.TextSHA256 != strings.Repeat("b", 64) {
		t.Fatalf("record audit = %+v", record)
	}
	assertAuditIdentity(t, *record, "tenant-a", "bot-a", "account-a", "session-a",
		"call-a", "acct-alpha", "profile-alpha")

	callerRead := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeCaller && event.JournalID == entry.JournalID
	})
	if callerRead == nil || callerRead.BotID != "bot-a" {
		t.Fatalf("caller read audit = %+v", callerRead)
	}
	operatorRead := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeOperator && event.JournalID == entry.JournalID
	})
	if operatorRead == nil || operatorRead.BotID != "" {
		t.Fatalf("operator read audit = %+v", operatorRead)
	}
	listRead := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeOperator && event.List
	})
	if listRead == nil || !listRead.List || listRead.Limit != 10 {
		t.Fatalf("list read audit = %+v", listRead)
	}
	reconcile := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationReconcile
	})
	if reconcile == nil || reconcile.JournalID != entry.JournalID ||
		reconcile.Reconciliation != ReconciliationOK || reconcile.Scope != AuditScopeOperator {
		t.Fatalf("reconcile audit = %+v", reconcile)
	}
	purge := find(func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationPurge
	})
	if purge == nil || purge.Purged != 1 || purge.Scope != AuditScopeSystem ||
		purge.TenantID != invocation.TenantID {
		t.Fatalf("purge audit = %+v", purge)
	}
}

func TestJournalAuditFailsClosed(t *testing.T) {
	journal, _, auditStore := newAuditedJournal(t)
	ctx := context.Background()
	invocation := testInvocation()
	request := Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandClick, LeaseID: "lease-1",
	}
	result := Result{Outcome: OutcomeUnknownOutcome, Attempted: true}

	auditStore.SetFailure(errors.New("audit down"))
	entry, err := journal.RecordUnknown(ctx, invocation, "req-1", request, result)
	if err == nil {
		t.Fatal("record succeeded while the audit ledger was down")
	}
	if entry.JournalID == "" {
		t.Fatal("the durable entry id was lost on an audit failure")
	}
	if len(auditStore.Events()) != 0 {
		t.Fatalf("failed audit store recorded events: %+v", auditStore.Events())
	}

	auditStore.SetFailure(nil)
	entry, err = journal.RecordUnknown(ctx, invocation, "req-2", request, result)
	if err != nil {
		t.Fatalf("record after recovery: %v", err)
	}
	auditStore.SetFailure(errors.New("audit down"))
	if _, err := journal.ForCaller(ctx, invocation, entry.JournalID); err == nil {
		t.Fatal("caller read succeeded while the audit ledger was down")
	}
	if _, err := journal.Reconcile(ctx, invocation.TenantID, entry.JournalID, ReconciliationOK); err == nil {
		t.Fatal("reconcile succeeded while the audit ledger was down")
	}
}

func TestJournalAuditCarriesNoPageContent(t *testing.T) {
	journal, _, auditStore := newAuditedJournal(t)
	ctx := context.Background()
	invocation := testInvocation()
	request := Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandFill, LeaseID: "lease-1", Args: Args{Value: "hunter2", Selector: "#password"},
	}
	if _, err := journal.RecordUnknown(ctx, invocation, "req-1", request, Result{
		Outcome: OutcomeUnknownOutcome, Attempted: true,
		Evidence: Evidence{
			HTML:       `<input value="hunter2"><p>Cookie: sessionid=abc</p>`,
			Text:       "Authorization: Bearer tok-live",
			HTMLSha256: strings.Repeat("c", 64),
		},
	}); err != nil {
		t.Fatalf("record: %v", err)
	}
	raw, err := json.Marshal(auditStore.Events())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"hunter2", "sessionid=abc", "Bearer", "<input", "Authorization"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("journal audit leaked %q: %s", forbidden, raw)
		}
	}
}
