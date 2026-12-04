//go:build sqlite

package storeadapter_test

// The storeadapter is the only binding between the BrowserPort journal
// business rules and the dialect-neutral store. This test proves the whole
// path on SQLite: host-assigned journalId, unknown-only record, caller read
// binding, operator read, reconciliation and purge. PostgreSQL is covered by
// the store-level tests.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/browserport/storeadapter"
	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteJournalRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "journal-control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "journal-adapter"); err != nil {
		t.Fatal(err)
	}
	journal, err := browserport.NewJournal(storeadapter.New(st), 0)
	if err != nil {
		t.Fatal(err)
	}
	invocation := browserport.Invocation{
		TenantID: tenant.String(), BotID: "bot-a", AccountID: uuid.NewString(),
		SessionID: uuid.NewString(), ToolCallID: "call-a", PluginID: "lens",
	}
	request := browserport.Request{
		Invocation: invocation, AccountRef: "lens-acct:1", ProfileRef: "lens-profile:1",
		Command: browserport.CommandClick,
	}
	entry, err := journal.RecordUnknown(ctx, invocation, "req-1", request, browserport.Result{
		Outcome: browserport.OutcomeUnknownOutcome, Attempted: true,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if entry.JournalID == "" || entry.PurgeAt.IsZero() {
		t.Fatalf("record returned %+v", entry)
	}

	caller, err := journal.ForCaller(ctx, invocation, entry.JournalID)
	if err != nil || caller.JournalID != entry.JournalID || caller.BotID != "bot-a" {
		t.Fatalf("caller read = %+v err=%v", caller, err)
	}
	foreign := invocation
	foreign.BotID = "bot-b"
	if _, err := journal.ForCaller(ctx, foreign, entry.JournalID); !errors.Is(err, browserport.ErrJournalNotFound) {
		t.Fatalf("foreign caller = %v, want ErrJournalNotFound", err)
	}
	operator, err := journal.ForOperator(ctx, tenant.String(), entry.JournalID)
	if err != nil || operator.JournalID != entry.JournalID {
		t.Fatalf("operator read = %+v err=%v", operator, err)
	}
	reconciled, err := journal.Reconcile(ctx, tenant.String(), entry.JournalID, browserport.ReconciliationOK)
	if err != nil || reconciled.Reconciliation != browserport.ReconciliationOK || reconciled.ReconciledAt == nil {
		t.Fatalf("reconcile = %+v err=%v", reconciled, err)
	}
	if _, err := journal.Reconcile(ctx, tenant.String(), entry.JournalID, browserport.ReconciliationFailed); !errors.Is(err, browserport.ErrJournalReconciled) {
		t.Fatalf("second reconcile = %v, want ErrJournalReconciled", err)
	}
	if deleted, err := journal.PurgeExpired(ctx, tenant.String()); err != nil || deleted != 0 {
		t.Fatalf("purge before retention = %d err=%v, want 0", deleted, err)
	}
}
