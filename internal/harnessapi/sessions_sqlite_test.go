//go:build sqlite

package harnessapi

// The session search/export SQL is PostgreSQL-only. A SQLite store has a
// non-nil ControlDB() (its control-file adapter), so the constructors must not
// hand that handle to this SQL: the reads stay unconfigured and fail closed
// with their historical errors. The list projection DOES have a SQLite form
// (sessions_sqlite.go) and is asserted to work here; search/export are the
// remaining slice boundary.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSessionReadsFailClosedOnSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	if st.Backend() != store.BackendSQLite {
		t.Fatalf("backend = %q, want sqlite", st.Backend())
	}
	if st.ControlDB() == nil {
		t.Fatal("SQLite store has no control-database handle; this test is not exercising the dialect gate")
	}

	lister := NewPGSessionLister(st)
	if lister == nil {
		t.Fatal("NewPGSessionLister returned nil for a SQLite store")
	}
	// The session list is a tenant-file projection on SQLite now: an unknown
	// tenant has no file/rows and answers the same empty page PostgreSQL does.
	page, err := lister.ListSessionSummaries(ctx, uuid.New(), 10, "")
	if err != nil {
		t.Fatalf("list on SQLite = %v, want an empty page", err)
	}
	if len(page.Sessions) != 0 {
		t.Fatalf("list on SQLite = %+v, want no sessions", page.Sessions)
	}

	query := NewPGSessionQuery(st)
	if query == nil {
		t.Fatal("NewPGSessionQuery returned nil for a SQLite store")
	}
	tenantID, sessionID := uuid.New(), uuid.New()
	if _, err := query.SearchMessages(ctx, tenantID, MessageSearchFilter{Text: "x"}); err == nil ||
		!strings.Contains(err.Error(), "session query has no database pool") {
		t.Fatalf("message search on SQLite = %v, want the no-pool fail-closed error", err)
	}
	if _, err := query.SearchSessions(ctx, tenantID, SessionSearchFilter{Text: "x"}); err == nil ||
		!strings.Contains(err.Error(), "session query has no database pool") {
		t.Fatalf("session search on SQLite = %v, want the no-pool fail-closed error", err)
	}
	if _, err := query.ExportMessages(ctx, tenantID, sessionID, ExportFilter{}); err == nil ||
		!strings.Contains(err.Error(), "session query has no database pool") {
		t.Fatalf("export on SQLite = %v, want the no-pool fail-closed error", err)
	}
}
