package store

// MCP app audit on SQLite (issue #712): the control-file table mirrors the
// PostgreSQL write/read contract (bounded detail, keyset cursor, app/action
// filters, tenant scoping including NULL-tenant rows), and the store method
// routes to it when sqlite is the backend.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteMCPAppAuditAppendAndList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-audit.db")
	st := openSQLiteTestStore(t, path)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := st.CreateTenantReport(ctx, tenant, "mcp-audit-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	server := "audit-fixture-" + uuid.NewString()
	session := uuid.New()
	base := time.Now().UTC().Truncate(time.Microsecond)

	first, err := st.AppendMCPAppAudit(ctx, MCPAppAuditEntry{
		TS: base, TenantID: &tenantA, SessionID: &session,
		Server: server, AppID: "mcpapp_0123456789abcdef",
		Action: "tools/call", Result: "ok", Detail: "tool=refresh",
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if first.AuditID == 0 || !first.TS.Equal(base) {
		t.Fatalf("first entry = %+v, want cursor and the stored timestamp", first)
	}
	second, err := st.AppendMCPAppAudit(ctx, MCPAppAuditEntry{
		TS: base.Add(time.Millisecond), TenantID: &tenantA,
		Server: server, AppID: "mcpapp_0123456789abcdef",
		Action: "ui/message", Result: "ok", Detail: "branch=discard",
	})
	if err != nil {
		t.Fatalf("append second: %v", err)
	}
	if second.AuditID <= first.AuditID {
		t.Fatalf("cursor did not advance: first=%d second=%d", first.AuditID, second.AuditID)
	}
	// A NULL-tenant row is a process-global catalogue event: visible to every
	// tenant's reader (the PostgreSQL product rule), and to a nil-tenant scan.
	global, err := st.AppendMCPAppAudit(ctx, MCPAppAuditEntry{
		TS: base, Server: server, AppID: "mcpapp_0123456789abcdef",
		Action: "catalogue.publish", Result: "ok", Detail: "generation=1",
	})
	if err != nil {
		t.Fatalf("append global: %v", err)
	}
	if global.TenantID != nil {
		t.Fatalf("global entry tenant = %v, want nil", global.TenantID)
	}

	// Filtering by app and action, keyset cursor, and tenant scope.
	entries, err := st.ListMCPAppAudit(ctx, &tenantA, "", "", first.AuditID, 10)
	if err != nil {
		t.Fatalf("list after cursor: %v", err)
	}
	if len(entries) != 2 || entries[0].AuditID != second.AuditID || entries[1].AuditID != global.AuditID {
		t.Fatalf("after-cursor list = %+v, want second + global", entries)
	}
	byAction, err := st.ListMCPAppAudit(ctx, &tenantA, "", "ui/message", 0, 10)
	if err != nil {
		t.Fatalf("list by action: %v", err)
	}
	if len(byAction) != 1 || byAction[0].Action != "ui/message" {
		t.Fatalf("action filter = %+v", byAction)
	}
	// Tenant B sees only the NULL-tenant row, never tenant A's rows.
	foreign, err := st.ListMCPAppAudit(ctx, &tenantB, "", "", 0, 10)
	if err != nil {
		t.Fatalf("list foreign: %v", err)
	}
	if len(foreign) != 1 || foreign[0].AuditID != global.AuditID {
		t.Fatalf("tenant B list = %+v, want only the global row", foreign)
	}
	all, err := st.ListMCPAppAudit(ctx, nil, "", "", 0, 10)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("nil-tenant list = %d rows, want 3", len(all))
	}

	// The detail is bounded and control-stripped even when a caller passes
	// something hostile, and action/result are required.
	noisy, err := st.AppendMCPAppAudit(ctx, MCPAppAuditEntry{
		TenantID: &tenantA, Server: server, AppID: "mcpapp_0123456789abcdef",
		Action: "resources/read", Result: "refused",
		Detail: "bad\x00\x07" + strings.Repeat("x", MCPAppAuditMaxDetail*2),
	})
	if err != nil {
		t.Fatalf("append noisy: %v", err)
	}
	if len(noisy.Detail) > MCPAppAuditMaxDetail {
		t.Fatalf("detail = %d bytes, over the %d-byte bound", len(noisy.Detail), MCPAppAuditMaxDetail)
	}
	if strings.ContainsAny(noisy.Detail, "\x00\x07") {
		t.Fatalf("detail kept control characters: %q", noisy.Detail)
	}
	if _, err := st.AppendMCPAppAudit(ctx, MCPAppAuditEntry{TenantID: &tenantA}); err == nil {
		t.Fatal("append without action/result was accepted")
	}

	// Rows survive a close/reopen of the control file (durable trail).
	st.Close()
	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen sqlite store: %v", err)
	}
	t.Cleanup(reopened.Close)
	reloaded, err := reopened.ListMCPAppAudit(ctx, &tenantA, "", "tools/call", 0, 10)
	if err != nil {
		t.Fatalf("list after reopen: %v", err)
	}
	if len(reloaded) != 1 || reloaded[0].AuditID != first.AuditID || reloaded[0].Detail != "tool=refresh" {
		t.Fatalf("after reopen = %+v, want the first row intact", reloaded)
	}
}
