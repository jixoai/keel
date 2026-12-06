//go:build sqlite

package harnessapi

// The session list, search and export projections on SQLite. The list lives in
// sessions_sqlite.go, the bounded transcript reads in session_query_sqlite.go.
// This file pins the seam behavior: a SQLite store answers real pages instead of
// the historical fail-closed error, and an unknown tenant answers the same empty
// page PostgreSQL does.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSessionReadsServeSQLite(t *testing.T) {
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
	// The session list is a tenant-file projection on SQLite: an unknown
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
	// Search and export are tenant-file reads now (session_query_sqlite.go):
	// an unknown tenant answers the empty page, not the old no-pool error.
	if hits, err := query.SearchMessages(ctx, tenantID, MessageSearchFilter{Text: "x"}); err != nil || len(hits.Hits) != 0 {
		t.Fatalf("message search on SQLite = %+v err=%v, want an empty page", hits, err)
	}
	if sessions, err := query.SearchSessions(ctx, tenantID, SessionSearchFilter{Text: "x"}); err != nil || len(sessions.Hits) != 0 {
		t.Fatalf("session search on SQLite = %+v err=%v, want an empty page", sessions, err)
	}
	if exported, err := query.ExportMessages(ctx, tenantID, sessionID, ExportFilter{}); err != nil || len(exported.Messages) != 0 {
		t.Fatalf("export on SQLite = %+v err=%v, want an empty page", exported, err)
	}
}
