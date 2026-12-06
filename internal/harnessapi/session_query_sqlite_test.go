//go:build sqlite

package harnessapi

// SQLite transcript search/export: the same page semantics as the PostgreSQL
// projection (title source, keyset cursor, hasMore rule, snippet, export text
// rule), now served from the tenant file.

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func openSQLiteQueryStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "search.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func TestSQLiteTranscriptSearchAndExport(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteQueryStore(t)
	tenant, otherTenant := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if created, err := st.CreateTenantReport(ctx, id, "search-"+id.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant: created=%v err=%v", created, err)
		}
	}
	query := NewPGSessionQuery(st)

	// Three sessions in the searched tenant with distinct update times, plus one
	// archived session and one session under another tenant.
	type fixture struct {
		sessionID uuid.UUID
		title     string
		archived  bool
		tenant    uuid.UUID
	}
	var fixtures []fixture
	for index := 0; index < 3; index++ {
		sessionID := uuid.New()
		title := fmt.Sprintf("refund analysis %d", index)
		if err := st.CreateSession(ctx, tenant, sessionID); err != nil {
			t.Fatalf("create session: %v", err)
		}
		if _, err := st.AppendEvent(ctx, tenant, sessionID, "user.message",
			map[string]any{"text": title}); err != nil {
			t.Fatalf("append user message: %v", err)
		}
		if _, err := st.AppendEvent(ctx, tenant, sessionID, "assistant.message",
			map[string]any{"text": "the refund channel doubled", "seqNote": index}); err != nil {
			t.Fatalf("append assistant message: %v", err)
		}
		fixtures = append(fixtures, fixture{sessionID: sessionID, title: title, tenant: tenant})
		// Distinct updated_at values make the keyset order deterministic.
		time.Sleep(2 * time.Millisecond)
	}
	archivedSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, archivedSession); err != nil {
		t.Fatalf("create archived session: %v", err)
	}
	if _, err := st.AppendEvent(ctx, tenant, archivedSession, "user.message",
		map[string]any{"text": "refund archived session"}); err != nil {
		t.Fatalf("append archived message: %v", err)
	}
	if found, err := st.ArchiveSession(ctx, tenant, archivedSession); err != nil || !found {
		t.Fatalf("archive session = %v err=%v", found, err)
	}
	otherSession := uuid.New()
	if err := st.CreateSession(ctx, otherTenant, otherSession); err != nil {
		t.Fatalf("create other session: %v", err)
	}
	if _, err := st.AppendEvent(ctx, otherTenant, otherSession, "user.message",
		map[string]any{"text": "refund in another tenant"}); err != nil {
		t.Fatalf("append other message: %v", err)
	}

	// --- message search -------------------------------------------------
	page, err := query.SearchMessages(ctx, tenant, MessageSearchFilter{Text: "refund", Limit: 2})
	if err != nil {
		t.Fatalf("search messages: %v", err)
	}
	if len(page.Hits) != 2 || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("first page = %d hits hasMore=%v cursor=%q, want 2/true/non-empty",
			len(page.Hits), page.HasMore, page.NextCursor)
	}
	// Newest first: the last fixture's assistant message leads.
	if page.Hits[0].SessionID != fixtures[2].sessionID.String() {
		t.Fatalf("first hit session = %s, want %s", page.Hits[0].SessionID, fixtures[2].sessionID)
	}
	if page.Hits[0].SessionTitle != "refund analysis 2" {
		t.Fatalf("first hit title = %q, want the derived first-user title", page.Hits[0].SessionTitle)
	}
	if page.Hits[0].Role != "assistant" || page.Hits[0].Kind != "assistant.message" {
		t.Fatalf("first hit kind = %q/%q", page.Hits[0].Kind, page.Hits[0].Role)
	}
	if !strings.Contains(page.Hits[0].Snippet, "refund") {
		t.Fatalf("first hit snippet = %q, want the matched text", page.Hits[0].Snippet)
	}
	// The archived session and the other tenant never appear.
	for _, hit := range page.Hits {
		if hit.SessionID == archivedSession.String() || hit.SessionID == otherSession.String() {
			t.Fatalf("search leaked a hidden session: %+v", hit)
		}
	}
	second, err := query.SearchMessages(ctx, tenant, MessageSearchFilter{Text: "refund", Limit: 2, After: page.NextCursor})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if len(second.Hits) == 0 {
		t.Fatalf("second page = empty, want the remaining hits")
	}
	seen := make(map[string]bool)
	for _, hit := range append(page.Hits, second.Hits...) {
		key := fmt.Sprintf("%s:%d", hit.SessionID, hit.Seq)
		if seen[key] {
			t.Fatalf("pagination repeated %s", key)
		}
		seen[key] = true
	}

	// A narrowed kind filter is honoured; a foreign tenant reads no rows.
	assistantOnly, err := query.SearchMessages(ctx, tenant, MessageSearchFilter{
		Text: "refund", Kind: "assistant.message", Limit: 10,
	})
	if err != nil {
		t.Fatalf("assistant-only search: %v", err)
	}
	if len(assistantOnly.Hits) != 3 {
		t.Fatalf("assistant-only hits = %d, want 3", len(assistantOnly.Hits))
	}
	for _, hit := range assistantOnly.Hits {
		if hit.Kind != "assistant.message" {
			t.Fatalf("kind filter leaked %q", hit.Kind)
		}
	}
	foreign, err := query.SearchMessages(ctx, otherTenant, MessageSearchFilter{Text: "refund", Limit: 10})
	if err != nil {
		t.Fatalf("other tenant search: %v", err)
	}
	if len(foreign.Hits) != 1 || foreign.Hits[0].SessionID != otherSession.String() {
		t.Fatalf("other tenant hits = %+v, want exactly its own session", foreign.Hits)
	}

	// --- session search -------------------------------------------------
	sessions, err := query.SearchSessions(ctx, tenant, SessionSearchFilter{Text: "refund", Limit: 2})
	if err != nil {
		t.Fatalf("search sessions: %v", err)
	}
	if len(sessions.Hits) != 2 || !sessions.HasMore {
		t.Fatalf("session page = %d hits hasMore=%v, want 2/true", len(sessions.Hits), sessions.HasMore)
	}
	if sessions.Hits[0].SessionID != fixtures[2].sessionID.String() {
		t.Fatalf("newest session hit = %s, want %s", sessions.Hits[0].SessionID, fixtures[2].sessionID)
	}
	if sessions.Hits[0].Title != "refund analysis 2" {
		t.Fatalf("session hit title = %q", sessions.Hits[0].Title)
	}
	if sessions.Hits[0].LastMessageAt == nil {
		t.Fatal("session hit has no last message time")
	}
	for _, hit := range sessions.Hits {
		if hit.SessionID == archivedSession.String() {
			t.Fatalf("session search leaked the archived session: %+v", hit)
		}
	}

	// --- export ---------------------------------------------------------
	export, err := query.ExportMessages(ctx, tenant, fixtures[1].sessionID, ExportFilter{Limit: 10})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if export.SessionID != fixtures[1].sessionID.String() || export.Title != fixtures[1].title {
		t.Fatalf("export header = %s/%q", export.SessionID, export.Title)
	}
	if len(export.Messages) != 2 {
		t.Fatalf("export messages = %d, want 2 (user + assistant)", len(export.Messages))
	}
	if export.Messages[0].Kind != "user.message" || export.Messages[0].Text != fixtures[1].title {
		t.Fatalf("first exported message = %+v", export.Messages[0])
	}
	if export.Messages[1].Kind != "assistant.message" || !strings.Contains(export.Messages[1].Text, "refund") {
		t.Fatalf("second exported message = %+v", export.Messages[1])
	}
	if export.Messages[0].At.IsZero() || export.Messages[0].At.Location() != time.UTC {
		t.Fatalf("exported time = %v, want UTC", export.Messages[0].At)
	}
	// A page after the first message returns the assistant message only.
	afterFirst, err := query.ExportMessages(ctx, tenant, fixtures[1].sessionID,
		ExportFilter{AfterSeq: export.Messages[0].Seq, Limit: 10})
	if err != nil {
		t.Fatalf("export after seq: %v", err)
	}
	if len(afterFirst.Messages) != 1 || afterFirst.Messages[0].Kind != "assistant.message" {
		t.Fatalf("export after seq = %+v", afterFirst.Messages)
	}
	// A one-row page reports hasMore and its cursor is the last returned seq.
	firstPage, err := query.ExportMessages(ctx, tenant, fixtures[1].sessionID, ExportFilter{Limit: 1})
	if err != nil {
		t.Fatalf("export page 1: %v", err)
	}
	if len(firstPage.Messages) != 1 || !firstPage.HasMore || firstPage.NextAfterSeq != firstPage.Messages[0].Seq {
		t.Fatalf("export page 1 = %+v next=%d hasMore=%v", firstPage, firstPage.NextAfterSeq, firstPage.HasMore)
	}
	// An unknown tenant answers an empty page rather than an error.
	unknown, err := query.ExportMessages(ctx, uuid.New(), fixtures[0].sessionID, ExportFilter{})
	if err != nil {
		t.Fatalf("export unknown tenant: %v", err)
	}
	if len(unknown.Messages) != 0 || unknown.Title != "" {
		t.Fatalf("unknown tenant export = %+v", unknown)
	}
}

// TestSQLiteExportAssistantContentArray pins the export text rule for an
// assistant message whose text lives in the content array: the text runs are
// joined with newlines (PostgreSQL's string_agg) and a non-text run is skipped.
func TestSQLiteExportAssistantContentArray(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteQueryStore(t)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "export-content"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "user.message",
		map[string]any{"text": "start"}); err != nil {
		t.Fatalf("append user: %v", err)
	}
	content := []map[string]any{
		{"type": "text", "text": "first run"},
		{"type": "imageRef", "blobId": uuid.New().String()},
		{"type": "text", "text": "second run"},
	}
	payload, err := json.Marshal(map[string]any{
		"text":    "fallback text",
		"content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "assistant.message", json.RawMessage(payload)); err != nil {
		t.Fatalf("append assistant: %v", err)
	}

	query := NewPGSessionQuery(st)
	page, err := query.ExportMessages(ctx, tenant, session, ExportFilter{Limit: 10})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(page.Messages) != 2 {
		t.Fatalf("export messages = %d, want 2", len(page.Messages))
	}
	if got, want := page.Messages[1].Text, "first run\nsecond run"; got != want {
		t.Fatalf("assistant export text = %q, want %q", got, want)
	}
	if page.Messages[1].TextTruncated {
		t.Fatal("short assistant text was reported truncated")
	}

	// An assistant message whose text runs join to exactly "" falls back to
	// payload.text (PostgreSQL's NULLIF), while two empty runs join to a
	// newline and win. Both rows stay exportable, and an event with no text at
	// all is admitted by neither rule (the page would otherwise carry an empty
	// row and silently shorten).
	if _, err := st.AppendEvent(ctx, tenant, session, "assistant.message", map[string]any{
		"text":    "single empty falls back",
		"content": []map[string]any{{"type": "text", "text": ""}},
	}); err != nil {
		t.Fatalf("append single-empty assistant: %v", err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "assistant.message", map[string]any{
		"text":    "two empties join",
		"content": []map[string]any{{"type": "text", "text": ""}, {"type": "text", "text": ""}},
	}); err != nil {
		t.Fatalf("append two-empty assistant: %v", err)
	}
	// A user message with no text field is not exportable at all.
	if _, err := st.AppendEvent(ctx, tenant, session, "user.message", map[string]any{
		"attachments": []string{"blob"},
	}); err != nil {
		t.Fatalf("append textless user message: %v", err)
	}
	full, err := query.ExportMessages(ctx, tenant, session, ExportFilter{Limit: 50})
	if err != nil {
		t.Fatalf("export full transcript: %v", err)
	}
	if len(full.Messages) != 4 {
		t.Fatalf("export messages = %d, want 4 (textless event excluded)", len(full.Messages))
	}
	var sawFallback, sawJoined bool
	for _, message := range full.Messages {
		switch message.Text {
		case "single empty falls back":
			sawFallback = true
		case "\n":
			sawJoined = true
		}
	}
	if !sawFallback || !sawJoined {
		t.Fatalf("exported texts = %+v, want the payload.text fallback and the newline join", full.Messages)
	}
}
