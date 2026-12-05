//go:build sqlite

package main

// Production assembly on SQLite: the same constructors newProductLayer uses
// build the auth_events audit writer and the durable unknown-outcome journal
// over a real core store. This closes the wiring gap between the package-level
// storeadapter tests and the serving graph without booting the full product.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteBrowserPortProductionAuditAndJournalWiring(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "browser-port-wiring.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "browser-port-wiring"); err != nil {
		t.Fatal(err)
	}

	auditor, err := newBrowserPortAuditor(st)
	if err != nil {
		t.Fatalf("production auditor: %v", err)
	}
	journal, err := newBrowserPortJournal(st)
	if err != nil {
		t.Fatalf("production journal: %v", err)
	}
	journal.SetAuditor(auditor)

	invocation := browserport.Invocation{
		TenantID: tenant.String(), BotID: "bot-a", AccountID: uuid.NewString(),
		SessionID: uuid.NewString(), ToolCallID: "call-a", PluginID: "lens",
	}
	request := browserport.Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: browserport.CommandClick, LeaseID: "lease-1",
	}
	entry, err := journal.RecordUnknown(ctx, invocation, "req-wiring", request, browserport.Result{
		Outcome: browserport.OutcomeUnknownOutcome, Attempted: true,
		Evidence: browserport.Evidence{HTMLSha256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
	})
	if err != nil {
		t.Fatalf("record unknown: %v", err)
	}
	if entry.JournalID == "" {
		t.Fatal("no journal id")
	}

	rows, err := st.ListAuthEvents(ctx, tenant, store.AuthEventFilter{
		Kind: string(browserport.AuditKindJournal),
	}, 10)
	if err != nil {
		t.Fatalf("list audit rows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d: %+v", len(rows), rows)
	}
	if rows[0].Detail["journal_id"] != entry.JournalID ||
		rows[0].Detail["request_id"] != "req-wiring" ||
		rows[0].Detail["profile_ref"] != "profile-alpha" ||
		rows[0].Detail["error_code"] != "unknown_outcome" {
		t.Fatalf("audit detail = %+v", rows[0].Detail)
	}
}
