package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// listSessionsFixture builds on ownerToolTestBackend and adds one Bot owned by
// the Owner Bot (so create_bot writes its chain) plus helpers to append
// sessions and share them.
type listSessionsFixture struct {
	t       *testing.T
	backend *ownerToolBackend
	ctx     context.Context
	tenant  uuid.UUID
}

func newListSessionsFixture(t *testing.T) *listSessionsFixture {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	return &listSessionsFixture{t: t, backend: backend, ctx: ctx, tenant: tenant}
}

func (f *listSessionsFixture) botSessionsAccount(botID string) uuid.UUID {
	bot, err := f.backend.store.GetBot(f.ctx, f.tenant, botID)
	if err != nil {
		f.t.Fatal(err)
	}
	profile, err := f.backend.store.GetProfile(f.ctx, f.tenant, bot.ProfileID)
	if err != nil {
		f.t.Fatal(err)
	}
	return profile.AccountID
}

func (f *listSessionsFixture) newSession(botID, title string, archived bool) uuid.UUID {
	id := uuid.New()
	account := f.botSessionsAccount(botID)
	if err := f.backend.store.CreateOwnedSession(f.ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: id, BotID: botID,
		AccountID: account, CreatedByAccountID: account,
	}); err != nil {
		f.t.Fatal(err)
	}
	if title != "" {
		if _, err := f.backend.store.AppendEvent(f.ctx, f.tenant, id, "user.message", map[string]any{"text": title}); err != nil {
			f.t.Fatal(err)
		}
	}
	if archived {
		if found, err := f.backend.store.ArchiveSession(f.ctx, f.tenant, id); err != nil || !found {
			f.t.Fatalf("archive: found=%v err=%v", found, err)
		}
	}
	return id
}

func (f *listSessionsFixture) shareWithOwner(sessionID uuid.UUID) {
	owner, err := f.backend.store.GetBot(f.ctx, f.tenant, ownerBotID)
	if err != nil {
		f.t.Fatal(err)
	}
	ownerProfile, err := f.backend.store.GetProfile(f.ctx, f.tenant, owner.ProfileID)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.backend.store.PutResourceRelation(f.ctx, store.ResourceRelation{
		TenantID: f.tenant, ResourceType: "session", ResourceID: sessionID.String(),
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: ownerProfile.AccountID.String(), CreatedBy: ownerProfile.AccountID,
	}); err != nil {
		f.t.Fatal(err)
	}
}

type listSessionsPayload struct {
	Sessions []struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
		BotID     string `json:"botId"`
		Archived  bool   `json:"archived"`
		CreatedAt string `json:"createdAt"`
		UpdatedAt string `json:"updatedAt"`
	} `json:"sessions"`
	Count     int  `json:"count"`
	Truncated bool `json:"truncated"`
}

func decodeListSessions(t *testing.T, structured any) listSessionsPayload {
	t.Helper()
	encoded, err := json.Marshal(structured)
	if err != nil {
		t.Fatal(err)
	}
	var payload listSessionsPayload
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestOwnerToolListSessionsReturnsOnlyVisibleSessions(t *testing.T) {
	f := newListSessionsFixture(t)
	botID := createBotForTest(t, f.backend, f.ctx,
		`{"name":"Session Owner","botId":"session-owner","tools":["read"],"permissions":["file.read"]}`)

	// Three sessions of the target bot: hidden (no relation for the Owner Bot),
	// shared (viewer relation), and archived (shared). Also the Owner Bot's own
	// ambient session is visible through its owner relation.
	hidden := f.newSession(botID, "hidden title", false)
	shared := f.newSession(botID, "shared title", false)
	f.shareWithOwner(shared)
	archived := f.newSession(botID, "archived shared title", true)
	f.shareWithOwner(archived)

	// Unfiltered list: the Owner Bot's ambient session and the shared active
	// session appear; the hidden and archived ones do not.
	result, err := f.backend.Invoke(f.ctx, toolsurface.ActionListSessions, json.RawMessage(`{"limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("list_sessions refused: %+v", result.StructuredContent)
	}
	payload := decodeListSessions(t, result.StructuredContent)
	ids := make(map[string]bool, len(payload.Sessions))
	for _, row := range payload.Sessions {
		ids[row.SessionID] = true
		if row.SessionID == hidden.String() || row.SessionID == archived.String() {
			t.Fatalf("invisible session leaked into list_sessions: %+v", row)
		}
		if row.Title == "hidden title" {
			t.Fatal("hidden session title leaked")
		}
		if row.CreatedAt == "" || row.UpdatedAt == "" || row.BotID == "" {
			t.Fatalf("session row missing required fields: %+v", row)
		}
	}
	if !ids[shared.String()] {
		t.Fatalf("shared session %s missing from list_sessions: %+v", shared, payload.Sessions)
	}
	if payload.Count != len(payload.Sessions) {
		t.Fatalf("count = %d, sections = %d", payload.Count, len(payload.Sessions))
	}

	// Filtered to the target bot: only the shared active session. The hidden
	// row is filtered out by the relation check, not by the bot filter.
	result, err = f.backend.Invoke(f.ctx, toolsurface.ActionListSessions,
		json.RawMessage(`{"botId":"`+botID+`","limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	payload = decodeListSessions(t, result.StructuredContent)
	if len(payload.Sessions) != 1 || payload.Sessions[0].SessionID != shared.String() {
		t.Fatalf("bot-filtered sessions = %+v, want only shared session %s", payload.Sessions, shared)
	}
	if payload.Sessions[0].Title != "shared title" || payload.Sessions[0].BotID != botID {
		t.Fatalf("session row = %+v", payload.Sessions[0])
	}

	// includeArchived:true adds the archived shared row.
	result, err = f.backend.Invoke(f.ctx, toolsurface.ActionListSessions,
		json.RawMessage(`{"botId":"`+botID+`","includeArchived":true,"limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	payload = decodeListSessions(t, result.StructuredContent)
	if len(payload.Sessions) != 2 {
		t.Fatalf("includeArchived sessions = %+v, want shared + archived", payload.Sessions)
	}
	foundArchived := false
	for _, row := range payload.Sessions {
		if row.SessionID == archived.String() && row.Archived {
			foundArchived = true
		}
	}
	if !foundArchived {
		t.Fatalf("archived session missing or not marked archived: %+v", payload.Sessions)
	}
}

// A bot whose sessions the caller has no relation to must answer a typed
// permission_denied, not an empty list, and must not leak the ids or titles.
func TestOwnerToolListSessionsRefusesWithoutRelation(t *testing.T) {
	f := newListSessionsFixture(t)
	botID := createBotForTest(t, f.backend, f.ctx,
		`{"name":"Private Bot","botId":"private-bot","tools":["read"],"permissions":["file.read"]}`)
	hidden := f.newSession(botID, "secret title", false)

	result, err := f.backend.Invoke(f.ctx, toolsurface.ActionListSessions,
		json.RawMessage(`{"botId":"`+botID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("list_sessions without relation was accepted: %+v", result.StructuredContent)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["permission"] != access.KeySessionRead {
		t.Fatalf("permission = %v, want %s", problem["permission"], access.KeySessionRead)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	if string(encoded) == "" {
		t.Fatal("empty refusal")
	}
	for _, leak := range []string{hidden.String(), "secret title"} {
		if strings.Contains(string(encoded), leak) {
			t.Fatalf("refusal leaked invisible session detail %q: %s", leak, encoded)
		}
	}
}

// Without session.read the key-level gate denies even before a relation.
func TestOwnerToolListSessionsRequiresSessionReadGrant(t *testing.T) {
	f := newListSessionsFixture(t)
	narrowOwnerHarness(t, f.backend, f.tenant, []string{access.KeyBotRead, access.KeyPermissionRead})

	result, err := f.backend.Invoke(f.ctx, toolsurface.ActionListSessions, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("list_sessions without session.read was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["permission"] != access.KeySessionRead {
		t.Fatalf("permission = %v, want %s", problem["permission"], access.KeySessionRead)
	}
}

func TestOwnerToolListSessionsBoundsLimitAndTruncates(t *testing.T) {
	f := newListSessionsFixture(t)
	botID := createBotForTest(t, f.backend, f.ctx,
		`{"name":"Many Sessions","botId":"many-sessions","tools":["read"],"permissions":["file.read"]}`)
	visible := make([]uuid.UUID, 0, 3)
	for i := 0; i < 3; i++ {
		id := f.newSession(botID, "visible session", false)
		f.shareWithOwner(id)
		visible = append(visible, id)
	}

	result, err := f.backend.Invoke(f.ctx, toolsurface.ActionListSessions,
		json.RawMessage(`{"botId":"`+botID+`","limit":1}`))
	if err != nil {
		t.Fatal(err)
	}
	payload := decodeListSessions(t, result.StructuredContent)
	if len(payload.Sessions) != 1 || payload.Count != 1 {
		t.Fatalf("limit 1 returned %+v", payload)
	}
	if !payload.Truncated {
		t.Fatal("limit 1 with 3 visible sessions did not mark truncated")
	}

	result, err = f.backend.Invoke(f.ctx, toolsurface.ActionListSessions,
		json.RawMessage(`{"botId":"`+botID+`","limit":0}`))
	if err != nil {
		t.Fatal(err)
	}
	payload = decodeListSessions(t, result.StructuredContent)
	if len(payload.Sessions) != 3 || payload.Truncated {
		t.Fatalf("default limit returned %+v, want all 3 visible rows untruncated", payload)
	}

	// The limit is clamped at 200; invalid JSON and wrong argument shapes are
	// typed invalid_arguments.
	result, err = f.backend.Invoke(f.ctx, toolsurface.ActionListSessions, json.RawMessage(`{"limit":99999}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("large limit refused instead of clamped/empty: %+v", result.StructuredContent)
	}
	result, err = f.backend.Invoke(f.ctx, toolsurface.ActionListSessions, json.RawMessage(`{`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("malformed JSON was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
}
