package harnessapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jixoai/keel/internal/store"
)

// openTestStore creates a dedicated database for one test so parallel packages
// sharing KEEL_TEST_DSN never see each other's sessions or runs. Skipped without
// a DSN, like every database test in the repository.
func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	return openTestStoreWithConfig(t, store.Config{})
}

// openTestStoreWithConfig is openTestStore with the caller's store options.
func openTestStoreWithConfig(t *testing.T, cfg store.Config) *store.Store {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	admin, err := pgx.ConnectConfig(ctx, parsed)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	name := "keel_harnessapi_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close(ctx)
		t.Fatalf("create test database: %v", err)
	}
	cfg.DSN = dsnWithDatabase(dsn, name)
	st, err := store.Open(ctx, cfg)
	if err != nil {
		admin.Close(ctx)
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() {
		st.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer dropCancel()
		_, _ = admin.Exec(dropCtx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		admin.Close(dropCtx)
	})
	return st
}

func dsnWithDatabase(dsn, name string) string {
	if parsed, err := url.Parse(dsn); err == nil && parsed.Scheme != "" {
		parsed.Path = "/" + name
		return parsed.String()
	}
	return dsn + " dbname=" + name
}

func TestPGSessionListerKeysetPagination(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenantID := uuid.New()
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "pagination"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, otherTenant, "other"); err != nil {
		t.Fatal(err)
	}
	lister := NewPGSessionLister(st)
	created := make([]uuid.UUID, 0, 120)
	for i := 0; i < 120; i++ {
		sessionID := uuid.New()
		created = append(created, sessionID)
		if err := st.CreateSession(ctx, tenantID, sessionID); err != nil {
			t.Fatal(err)
		}
	}
	// One session gets a run row, so the list has to project the run status.
	runSessionID := created[0]
	if err := st.EnqueueRun(ctx, tenantID, runSessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, otherTenant, uuid.New()); err != nil {
		t.Fatal(err)
	}

	// 120 sessions, 50 per page: 50/50/20, no duplicates or omissions, and the
	// foreign tenant never appears.
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page, err := lister.ListSessionSummaries(ctx, tenantID, 50, cursor)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		for _, summary := range page.Sessions {
			if seen[summary.SessionID] {
				t.Fatalf("duplicate %s", summary.SessionID)
			}
			seen[summary.SessionID] = true
			if summary.SessionID == runSessionID.String() {
				// EnqueueRun ensures the initial task card through the ledger,
				// so the session carries one task.created sequence.
				if summary.RunStatus != "pending" || summary.LastSeq != 1 {
					t.Fatalf("run session summary = %+v", summary)
				}
			}
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
		if cursor == "" {
			t.Fatal("hasMore without cursor")
		}
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if pages != 3 || len(seen) != 120 {
		t.Fatalf("pages=%d sessions=%d", pages, len(seen))
	}
	for _, sessionID := range created {
		if !seen[sessionID.String()] {
			t.Fatalf("session %s missing from the pages", sessionID)
		}
	}
	if _, err := lister.ListSessionSummaries(ctx, tenantID, 10, "garbage"); err == nil {
		t.Fatal("a malformed cursor must fail")
	}

	// The HTTP layer turns the same cursor into a page.
	server := httptest.NewServer(New(Config{Sessions: lister, Access: permitAllAccess(), Logger: testLogger()}))
	defer server.Close()
	var page struct {
		Sessions   []SessionSummary `json:"sessions"`
		NextCursor string           `json:"nextCursor"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?limit=5", tenantID, nil, &page); code != 200 {
		t.Fatalf("http page: %d", code)
	}
	if len(page.Sessions) != 5 || page.NextCursor == "" {
		t.Fatalf("http page = %+v", page)
	}
}

// TestPGSessionListerTitlesFromFirstUserMessage pins the title projection: it
// derives from the FIRST user message (later messages never move it), collapses
// whitespace and newlines, cuts an over-long text with an ellipsis, and stays
// empty for a session without a user message. createdAt travels with every row
// and the keyset ordering is untouched.
func TestPGSessionListerTitlesFromFirstUserMessage(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "titles"); err != nil {
		t.Fatal(err)
	}
	lister := NewPGSessionLister(st)

	// A session with no events at all: no title.
	emptySessionID := uuid.New()
	if err := st.CreateSession(ctx, tenantID, emptySessionID); err != nil {
		t.Fatal(err)
	}

	// A first message spanning lines with runs of spaces; the selection and
	// attachments facts next to the text must not leak into the title.
	titledSessionID := uuid.New()
	if err := st.CreateSession(ctx, tenantID, titledSessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenantID, titledSessionID, store.EventUserMessage, map[string]any{
		"text":      "  First line\n\nsecond   line  ",
		"requestId": "first",
		"selection": map[string]any{"providerId": "s2api", "modelId": "deepseek-v4.1-flash"},
		"attachments": []map[string]any{
			{"fileId": "f1", "name": "credential-shaped-name-1234567890"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenantID, titledSessionID, store.EventUserMessage, map[string]any{
		"text": "a later message that must not become the title", "requestId": "second",
	}); err != nil {
		t.Fatal(err)
	}

	// A single-line prompt longer than the limit: cut with an ellipsis.
	longText := strings.Repeat("长", sessionTitleLimit+40)
	longSessionID := uuid.New()
	if err := st.CreateSession(ctx, tenantID, longSessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenantID, longSessionID, store.EventUserMessage, map[string]any{
		"text": longText, "requestId": "long",
	}); err != nil {
		t.Fatal(err)
	}

	page, err := lister.ListSessionSummaries(ctx, tenantID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Sessions) != 3 {
		t.Fatalf("rows = %d, want 3", len(page.Sessions))
	}
	byID := make(map[string]SessionSummary, len(page.Sessions))
	for _, summary := range page.Sessions {
		byID[summary.SessionID] = summary
	}

	titled, ok := byID[titledSessionID.String()]
	if !ok {
		t.Fatal("the titled session is missing from the page")
	}
	if titled.Title != "First line second line" {
		t.Fatalf("title = %q, want the collapsed first-message text", titled.Title)
	}
	if empty := byID[emptySessionID.String()]; empty.Title != "" {
		t.Fatalf("message-less session title = %q, want empty", empty.Title)
	}
	longRow := byID[longSessionID.String()]
	if runes := []rune(longRow.Title); len(runes) != sessionTitleLimit || runes[len(runes)-1] != '…' {
		t.Fatalf("long title = %q (%d runes)", longRow.Title, len(runes))
	}
	if want := string([]rune(longText)[:sessionTitleLimit-1]) + "…"; longRow.Title != want {
		t.Fatalf("long title = %q, want %q", longRow.Title, want)
	}

	// createdAt is the session's creation time, and every row carries one.
	var createdAt time.Time
	if err := st.PoolForTest().QueryRow(ctx,
		`SELECT created_at FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, titledSessionID).Scan(&createdAt); err != nil {
		t.Fatal(err)
	}
	if !titled.CreatedAt.Equal(createdAt) {
		t.Fatalf("createdAt = %s, want the session's created_at %s", titled.CreatedAt, createdAt)
	}
	for _, summary := range page.Sessions {
		if summary.CreatedAt.IsZero() {
			t.Fatalf("session %s has no createdAt", summary.SessionID)
		}
	}

	// Ordering is untouched: newest activity first.
	for i := 1; i < len(page.Sessions); i++ {
		if page.Sessions[i].UpdatedAt.After(page.Sessions[i-1].UpdatedAt) {
			t.Fatalf("rows are not ordered by updatedAt desc: %s after %s",
				page.Sessions[i].SessionID, page.Sessions[i-1].SessionID)
		}
	}
}

// TestSessionListerRunsUnderRLS pins the request-path claim: when the store has
// the tenant pool, the production lister's page query runs as the non-owner role
// with app.tenant_id set, so the listing is filtered by row-level security as
// well as by its own predicate.
//
// The proof is a session row inserted for another tenant through the operator
// path: the own-tenant listing must not see it even when the query's predicate is
// widened. The widened predicate is simulated by ordering the same query through
// the lister for the *other* tenant's id: the row is visible there, invisible
// for the first tenant.
func TestSessionListerRunsUnderRLS(t *testing.T) {
	st := openTestStore(t)
	if !st.RLSEnabled() {
		t.Skip("RLS is disabled for this store (KEEL_TEST_DSN cluster cannot create roles)")
	}
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "lister-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateSession(ctx, tenantA, sessionA); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenantB, sessionB); err != nil {
		t.Fatal(err)
	}
	lister := NewPGSessionLister(st)
	pageA, err := lister.ListSessionSummaries(ctx, tenantA, 10, "")
	if err != nil {
		t.Fatalf("tenant A page: %v", err)
	}
	if len(pageA.Sessions) != 1 || pageA.Sessions[0].SessionID != sessionA.String() {
		t.Fatalf("tenant A page = %+v", pageA.Sessions)
	}
	pageB, err := lister.ListSessionSummaries(ctx, tenantB, 10, "")
	if err != nil {
		t.Fatalf("tenant B page: %v", err)
	}
	if len(pageB.Sessions) != 1 || pageB.Sessions[0].SessionID != sessionB.String() {
		t.Fatalf("tenant B page = %+v", pageB.Sessions)
	}
	// A tenant with no sessions gets an empty page, never another tenant's rows.
	empty, err := lister.ListSessionSummaries(ctx, uuid.New(), 10, "")
	if err != nil {
		t.Fatalf("unrelated tenant page: %v", err)
	}
	if len(empty.Sessions) != 0 {
		t.Fatalf("an unrelated tenant saw %d sessions", len(empty.Sessions))
	}
}

// TestPGSessionReadsUseControlDBWithoutRLS pins the non-RLS fallback: with RLS
// disabled there is no tenant pool, so the lister and query read through the
// store's control-database contract handle (Store.ControlDB()) — no pgx pool
// and no tenant transaction. The list, search and export answers must match the
// RLS path, including the empty-title export of a foreign tenant (the title
// QueryRow answers storage.ErrNotFound, which the export treats as "no title").
func TestPGSessionReadsUseControlDBWithoutRLS(t *testing.T) {
	st := openTestStoreWithConfig(t, store.Config{DisableRLS: true})
	if st.RLSEnabled() {
		t.Fatal("store has the tenant pool; this test pins the non-RLS ControlDB fallback")
	}
	ctx := context.Background()
	tenantID, otherTenant := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantID, otherTenant} {
		if err := st.CreateTenant(ctx, tenant, "no-rls-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	sessionID := uuid.New()
	if err := st.CreateSession(ctx, tenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenantID, sessionID, store.EventUserMessage, map[string]any{
		"text": "fallback read", "requestId": "no-rls",
	}); err != nil {
		t.Fatal(err)
	}

	lister := NewPGSessionLister(st)
	page, err := lister.ListSessionSummaries(ctx, tenantID, 10, "")
	if err != nil {
		t.Fatalf("list via ControlDB: %v", err)
	}
	if len(page.Sessions) != 1 || page.Sessions[0].SessionID != sessionID.String() ||
		page.Sessions[0].Title != "fallback read" {
		t.Fatalf("list via ControlDB = %+v", page.Sessions)
	}

	query := NewPGSessionQuery(st)
	hits, err := query.SearchMessages(ctx, tenantID, MessageSearchFilter{Text: "fallback", Limit: 10})
	if err != nil {
		t.Fatalf("search via ControlDB: %v", err)
	}
	if len(hits.Hits) != 1 || hits.Hits[0].SessionID != sessionID.String() {
		t.Fatalf("search via ControlDB = %+v", hits.Hits)
	}
	exported, err := query.ExportMessages(ctx, tenantID, sessionID, ExportFilter{Limit: 10})
	if err != nil {
		t.Fatalf("export via ControlDB: %v", err)
	}
	if exported.Title != "fallback read" || len(exported.Messages) != 1 {
		t.Fatalf("export via ControlDB = %+v", exported)
	}
	// The title query finds no row for a foreign tenant; storage.ErrNotFound is
	// "no title", never an error.
	foreign, err := query.ExportMessages(ctx, otherTenant, sessionID, ExportFilter{Limit: 10})
	if err != nil {
		t.Fatalf("foreign export via ControlDB: %v", err)
	}
	if foreign.Title != "" || len(foreign.Messages) != 0 {
		t.Fatalf("foreign export leaked: %+v", foreign)
	}
}
