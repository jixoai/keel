package harnessapi

// Work IA HTTP/projection coverage over a real SQLite tenant (change
// keel-work-ia, T0 S.2/S.3). The same routes the CLI consumes are exercised
// here: project create/member/link, session projection modes, and pin/reorder
// with the typed 409.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

func newWorkIATestAPI(t *testing.T) (*Server, *store.Store, uuid.UUID, uuid.UUID, string) {
	api, st, tenant, accountID, botID, _ := newWorkIATestAPIWithAccess(t)
	return api, st, tenant, accountID, botID
}

// newWorkIATestAPIWithAccess is newWorkIATestAPI plus the fake access seam, so a
// test can narrow session visibility after the fixture is built.
func newWorkIATestAPIWithAccess(t *testing.T) (*Server, *store.Store, uuid.UUID, uuid.UUID, string, *fakeAccess) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "work-ia.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "work-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "客服专员", Instruction: "Be kind.",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "客服一号",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccess{
		principal:  access.Principal{TenantID: tenant, AccountID: account.ID},
		visibleAll: true,
		grants: access.Grants{
			access.KeySessionPin:    access.ScopeAll,
			access.KeyProjectRead:   access.ScopeTenant,
			access.KeyProjectManage: access.ScopeTenant,
		},
	}
	api := New(Config{
		Identity: st,
		Access:   fa,
		Sessions: NewPGSessionLister(st),
		Logger:   testLogger(),
	})
	return api, st, tenant, account.ID, bot.ID, fa
}

func createWorkIASession(t *testing.T, st *store.Store, tenant, accountID uuid.UUID, botID string, text string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: botID,
		AccountID: accountID, CreatedByAccountID: accountID,
	}); err != nil {
		t.Fatal(err)
	}
	if text != "" {
		if _, err := st.AppendEvent(ctx, tenant, sessionID, "user.message", map[string]any{"text": text}); err != nil {
			t.Fatal(err)
		}
	}
	return sessionID
}

// waitClockAdvance blocks until the wall clock's microsecond value moves past
// observed, which must have been read after the previous store write returned.
// The store stamps events and sessions with time.Now().UnixMicro() (microsNow
// in internal/store), and Windows' system clock only ticks every ~15.6ms: two
// writes issued microseconds apart can carry the same timestamp, and a
// projection ordering by that column then falls back to the session id. A
// fixed sleep cannot prove a tick elapsed (Windows sleeps only guarantee
// "at least", and 2ms is shorter than one tick), so wait for the clock edge
// itself. Everything scheduled after this returns is strictly later than every
// write that returned before it was called.
func waitClockAdvance(t *testing.T, observed time.Time) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().UnixMicro() <= observed.UnixMicro() {
		if time.Now().After(deadline) {
			t.Fatalf("wall clock did not advance past %s; a frozen or stepped-back clock cannot order the writes under test",
				observed.UTC().Format(time.RFC3339Nano))
		}
		time.Sleep(time.Millisecond) // poll the clock edge, not a bet on the duration
	}
}

func decodeWorkBody(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", recorder.Body.String(), err)
	}
	return body
}

func TestWorkIAProjectRoutesAndProjection(t *testing.T) {
	api, st, tenant, accountID, botID := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	// Create a project with an explicit member and an image logo reference.
	logoID := completeTestBlob(t, st, tenant, "image/png")
	created := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
		"name": "售后支持", "description": "退款与换货", "memberBotIds": []string{botID},
		"logo": map[string]any{"fileId": logoID.String()},
	}, nil)
	if created != http.StatusCreated {
		t.Fatalf("create project = %d", created)
	}
	var projectAnswer struct {
		Project struct {
			ProjectID string `json:"projectId"`
			Name      string `json:"name"`
		} `json:"project"`
	}
	// Re-read through the list route (the create body is asserted below).
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &projectAnswer); code != http.StatusOK {
		t.Fatalf("list projects = %d", code)
	}
	_ = projectAnswer
	var list struct {
		Projects []struct {
			ProjectID string `json:"projectId"`
			Name      string `json:"name"`
		} `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &list); code != http.StatusOK || len(list.Projects) != 1 {
		t.Fatalf("list = %d %+v", code, list)
	}
	projectID := list.Projects[0].ProjectID
	if list.Projects[0].Name != "售后支持" {
		t.Fatalf("project name = %q", list.Projects[0].Name)
	}

	sessionID := createWorkIASession(t, st, tenant, accountID, botID, "退款流程")
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+projectID+"/sessions", tenant,
		map[string]any{"sessionId": sessionID.String()}, nil); code != http.StatusCreated {
		t.Fatalf("link session = %d", code)
	}

	// The session projection carries the Bot summary, last user message, latest
	// session creation and the project chip.
	var page struct {
		Sessions []struct {
			SessionID              string  `json:"sessionId"`
			LastUserMessageAt      *string `json:"lastUserMessageAt"`
			LatestSessionCreatedAt *string `json:"latestSessionCreatedAt"`
			Bot                    *struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Title string `json:"title"`
			} `json:"bot"`
			ProjectChips []struct {
				ProjectID string `json:"projectId"`
				Name      string `json:"name"`
			} `json:"projectChips"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions", tenant, nil, &page); code != http.StatusOK {
		t.Fatalf("sessions = %d", code)
	}
	if len(page.Sessions) != 1 {
		t.Fatalf("sessions = %+v", page.Sessions)
	}
	row := page.Sessions[0]
	if row.Bot == nil || row.Bot.ID != botID || row.Bot.Name != "客服一号" || row.Bot.Title != "客服专员" {
		t.Fatalf("bot = %+v", row.Bot)
	}
	if row.LastUserMessageAt == nil || *row.LastUserMessageAt == "" {
		t.Fatalf("lastUserMessageAt missing: %+v", row)
	}
	if row.LatestSessionCreatedAt == nil || *row.LatestSessionCreatedAt == "" {
		t.Fatalf("latestSessionCreatedAt missing: %+v", row)
	}
	if len(row.ProjectChips) != 1 || row.ProjectChips[0].ProjectID != projectID {
		t.Fatalf("chips = %+v", row.ProjectChips)
	}

	// Project detail exposes the explicit member and its L2 latest session.
	var detail struct {
		Members []struct {
			BotID string `json:"botId"`
		} `json:"members"`
		Bots []struct {
			BotID         string `json:"botId"`
			LatestSession *struct {
				SessionID string `json:"sessionId"`
			} `json:"latestSession"`
		} `json:"bots"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID, tenant, nil, &detail); code != http.StatusOK {
		t.Fatalf("detail = %d", code)
	}
	if len(detail.Members) != 1 || detail.Members[0].BotID != botID {
		t.Fatalf("members = %+v", detail.Members)
	}
	if len(detail.Bots) != 1 || detail.Bots[0].LatestSession == nil || detail.Bots[0].LatestSession.SessionID != sessionID.String() {
		t.Fatalf("bots = %+v", detail.Bots)
	}

	// Session → projects route.
	var sessionProjects struct {
		Projects []struct {
			ProjectID string `json:"projectId"`
		} `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions/"+sessionID.String()+"/projects", tenant, nil, &sessionProjects); code != http.StatusOK {
		t.Fatalf("session projects = %d", code)
	}
	if len(sessionProjects.Projects) != 1 || sessionProjects.Projects[0].ProjectID != projectID {
		t.Fatalf("session projects = %+v", sessionProjects.Projects)
	}

	// Archive hides the project from the default list.
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+projectID+"/archive", tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("archive = %d", code)
	}
	var active struct {
		Projects []any `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &active); code != http.StatusOK || len(active.Projects) != 0 {
		t.Fatalf("active = %d %+v", code, active)
	}
	_ = ctx
}

func TestWorkIAProjectLinkWithoutMembership(t *testing.T) {
	api, st, tenant, accountID, botID := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()

	// A project with zero members: creating one is allowed.
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "无成员项目"}, nil); code != http.StatusCreated {
		t.Fatalf("create zero-member project = %d", code)
	}
	var list struct {
		Projects []struct {
			ProjectID string `json:"projectId"`
		} `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &list); code != http.StatusOK || len(list.Projects) != 1 {
		t.Fatalf("list = %d %+v", code, list)
	}
	projectID := list.Projects[0].ProjectID

	// Linking a non-member Bot's session succeeds and does not add membership.
	sessionID := createWorkIASession(t, st, tenant, accountID, botID, "非成员会话")
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+projectID+"/sessions", tenant,
		map[string]any{"sessionId": sessionID.String()}, nil); code != http.StatusCreated {
		t.Fatalf("non-member link = %d", code)
	}
	var members struct {
		Members []any `json:"members"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID+"/members", tenant, nil, &members); code != http.StatusOK || len(members.Members) != 0 {
		t.Fatalf("members after non-member link = %d %+v", code, members)
	}
	var links struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID+"/sessions", tenant, nil, &links); code != http.StatusOK || len(links.Sessions) != 1 || links.Sessions[0].SessionID != sessionID.String() {
		t.Fatalf("links after non-member link = %d %+v", code, links)
	}

	// addMember=true remains the explicit opt-in that also adds membership.
	optInSession := createWorkIASession(t, st, tenant, accountID, botID, "显式加入")
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+projectID+"/sessions", tenant,
		map[string]any{"sessionId": optInSession.String(), "addMember": true}, nil); code != http.StatusCreated {
		t.Fatalf("opt-in link = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID+"/members", tenant, nil, &members); code != http.StatusOK || len(members.Members) != 1 {
		t.Fatalf("members after opt-in link = %d %+v", code, members)
	}

	// Create from a session without memberBotIds: session linked, no member.
	fromSessionID := createWorkIASession(t, st, tenant, accountID, botID, "新建自会话")
	created := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "来自会话", "sessionId": fromSessionID.String()}, nil)
	if created != http.StatusCreated {
		t.Fatalf("create from session = %d", created)
	}
	var createdList struct {
		Projects []struct {
			ProjectID string `json:"projectId"`
			Name      string `json:"name"`
		} `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &createdList); code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	fromSessionProject := ""
	for _, project := range createdList.Projects {
		if project.Name == "来自会话" {
			fromSessionProject = project.ProjectID
		}
	}
	if fromSessionProject == "" {
		t.Fatalf("create-from-session project missing: %+v", createdList.Projects)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+fromSessionProject+"/members", tenant, nil, &members); code != http.StatusOK || len(members.Members) != 0 {
		t.Fatalf("create-from-session members = %d %+v", code, members)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+fromSessionProject+"/sessions", tenant, nil, &links); code != http.StatusOK || len(links.Sessions) != 1 || links.Sessions[0].SessionID != fromSessionID.String() {
		t.Fatalf("create-from-session links = %d %+v", code, links)
	}
}

func TestWorkIAProjectionOrdering(t *testing.T) {
	api, st, tenant, accountID, botID := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	// A second Bot and two sessions. The Owner speaks to bot one, then bot two,
	// then bot one replies (bot reply must not move Bots L1).
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "发布守门员"})
	if err != nil {
		t.Fatal(err)
	}
	account2, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot2-" + tenant.String()[:8], DisplayName: "Bot Two", Kind: "bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile2, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account2.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot2, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot2-" + tenant.String()[:8], Name: "发布守门员",
		ProfileID: profile2.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`), Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	session1 := createWorkIASession(t, st, tenant, accountID, botID, "first")
	// Separation 1 of 2. The Bots projection orders each Bot by its latest
	// Owner message, and the session list's Projects projection orders by the
	// session's created_at, so both compare the "first" write against the
	// session-2 writes below. A fixed time.Sleep(2ms) cannot separate them on
	// Windows: the system clock ticks every ~15.6ms and time.Sleep guarantees
	// only "at least" the requested duration, so the two writes can share one
	// tick and the order then falls back to the session id (the failure in
	// #270). Wait for the clock edge instead; every write after it is strictly
	// later than every write before it.
	waitClockAdvance(t, time.Now())
	session2 := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: session2, BotID: bot2.ID,
		AccountID: account2.ID, CreatedByAccountID: accountID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session2, "user.message", map[string]any{"text": "second"}); err != nil {
		t.Fatal(err)
	}
	// Separation 2 of 2. The Sessions projection orders by updated_at, and the
	// assistant reply below must land strictly after session2's "second"
	// write; without it the two would share a Windows clock tick and the order
	// would be decided by the session id rather than by the reply under test.
	waitClockAdvance(t, time.Now())
	if _, err := st.AppendEvent(ctx, tenant, session1, "assistant.message", map[string]any{"text": "bot reply"}); err != nil {
		t.Fatal(err)
	}

	// Bots mode: bot2's latest Owner message is newer than bot1's, even though
	// bot1's session was updated by the assistant reply.
	var bots struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
			Bot       *struct {
				ID string `json:"id"`
			} `json:"bot"`
			LastUserMessageAt *time.Time `json:"lastUserMessageAt"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?view=bots", tenant, nil, &bots); code != http.StatusOK {
		t.Fatalf("bots = %d", code)
	}
	if len(bots.Sessions) != 2 || bots.Sessions[0].SessionID != session2.String() {
		t.Fatalf("bots order = %+v", bots.Sessions)
	}
	if bots.Sessions[0].Bot == nil || bots.Sessions[0].Bot.ID != bot2.ID {
		t.Fatalf("bots first bot = %+v", bots.Sessions[0].Bot)
	}
	// The order above is only meaningful if the timestamps it sorts by differ;
	// a tie would be resolved by the session id instead. Say so explicitly when
	// the separation failed, rather than reporting an inexplicable order.
	if bots.Sessions[0].LastUserMessageAt == nil || bots.Sessions[1].LastUserMessageAt == nil ||
		!bots.Sessions[0].LastUserMessageAt.After(*bots.Sessions[1].LastUserMessageAt) {
		t.Fatalf("bots lastUserMessageAt = %v, %v, want bot2's Owner message strictly later",
			bots.Sessions[0].LastUserMessageAt, bots.Sessions[1].LastUserMessageAt)
	}

	// Sessions mode: the assistant reply advanced session1's updated_at.
	var sessions struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?view=sessions", tenant, nil, &sessions); code != http.StatusOK {
		t.Fatalf("sessions = %d", code)
	}
	if len(sessions.Sessions) != 2 || sessions.Sessions[0].SessionID != session1.String() {
		t.Fatalf("sessions order = %+v", sessions.Sessions)
	}

	// Projects mode only returns linked sessions, newest created first.
	project, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "p",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, botID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, session1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, session2, false); err != nil {
		t.Fatal(err)
	}
	// No separation is needed between the two links: the Projects projection
	// orders by the SESSION created_at, not by the link row, so separation 1
	// above already makes session2 strictly newer than session1. The order
	// asserted below is therefore a fact about the two session creations, not
	// about the order these links landed in.
	var projectView struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?view=projects", tenant, nil, &projectView); code != http.StatusOK {
		t.Fatalf("projects view = %d", code)
	}
	if len(projectView.Sessions) != 2 || projectView.Sessions[0].SessionID != session2.String() {
		t.Fatalf("projects order = %+v", projectView.Sessions)
	}
}

func TestWorkIAPinRoutesAndConflict(t *testing.T) {
	api, st, tenant, accountID, botID := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	session1 := createWorkIASession(t, st, tenant, accountID, botID, "one")
	session2 := createWorkIASession(t, st, tenant, accountID, botID, "two")

	var pinned struct {
		SortVersion int64 `json:"sortVersion"`
		Pin         struct {
			SessionID string `json:"sessionId"`
		} `json:"pin"`
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/"+session1.String(), tenant, nil, &pinned); code != http.StatusOK {
		t.Fatalf("pin 1 = %d", code)
	}
	if pinned.SortVersion != 1 || pinned.Pin.SessionID != session1.String() {
		t.Fatalf("pin 1 = %+v", pinned)
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/"+session2.String(), tenant, nil, &pinned); code != http.StatusOK {
		t.Fatalf("pin 2 = %d", code)
	}
	if pinned.SortVersion != 2 {
		t.Fatalf("pin 2 version = %d", pinned.SortVersion)
	}

	var list struct {
		Pins []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
		SortVersion int64 `json:"sortVersion"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/session-pins", tenant, nil, &list); code != http.StatusOK {
		t.Fatalf("pins = %d", code)
	}
	if list.SortVersion != 2 || len(list.Pins) != 2 || list.Pins[0].SessionID != session2.String() {
		t.Fatalf("pins = %+v", list)
	}

	var reordered struct {
		SortVersion int64 `json:"sortVersion"`
		Pins        []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/pins/order", tenant,
		map[string]any{"sessionIds": []string{session1.String(), session2.String()}, "sortVersion": 2}, &reordered); code != http.StatusOK {
		t.Fatalf("reorder = %d", code)
	}
	if reordered.SortVersion != 3 || reordered.Pins[0].SessionID != session1.String() {
		t.Fatalf("reordered = %+v", reordered)
	}

	var conflict struct {
		Code        string `json:"code"`
		SortVersion int64  `json:"sortVersion"`
		Pins        []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
	}
	code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/order", tenant,
		map[string]any{"sessionIds": []string{session2.String(), session1.String()}, "sortVersion": 2}, &conflict)
	if code != http.StatusConflict {
		t.Fatalf("stale reorder = %d", code)
	}
	if conflict.Code != "pin_version_conflict" || conflict.SortVersion != 3 || len(conflict.Pins) != 2 {
		t.Fatalf("conflict = %+v", conflict)
	}
	// The conflict did not overwrite the successful order.
	if conflict.Pins[0].SessionID != session1.String() {
		t.Fatalf("conflict order = %+v", conflict.Pins)
	}

	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/session-pins/"+session1.String(), tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("unpin = %d", code)
	}
}

func TestWorkIASharedSessionsOnlyInSessionsMode(t *testing.T) {
	api, st, tenant, accountID, botID := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	// A second Bot owned by another account, with a session shared to a viewer.
	otherAccount, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "other-" + tenant.String()[:8],
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "共享 Bot"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: otherAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot2, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "shared-" + tenant.String()[:8], Name: "共享 Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`), Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	mine := createWorkIASession(t, st, tenant, accountID, botID, "mine")
	shared := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: shared, BotID: bot2.ID,
		AccountID: otherAccount.ID, CreatedByAccountID: otherAccount.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, shared, "user.message", map[string]any{"text": "shared"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "session", ResourceID: shared.String(),
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: accountID.String(), CreatedBy: otherAccount.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// Link both into a project: Bots/Projects must exclude the shared row.
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, botID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, mine, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, shared, false); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"bots", "projects"} {
		var page struct {
			Sessions []struct {
				SessionID string `json:"sessionId"`
			} `json:"sessions"`
		}
		if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?view="+mode, tenant, nil, &page); code != http.StatusOK {
			t.Fatalf("%s = %d", mode, code)
		}
		if len(page.Sessions) != 1 || page.Sessions[0].SessionID != mine.String() {
			t.Fatalf("%s must exclude shared: %+v", mode, page.Sessions)
		}
	}
	var flat struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
			Shared    bool   `json:"shared"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sessions?view=sessions", tenant, nil, &flat); code != http.StatusOK {
		t.Fatalf("sessions = %d", code)
	}
	if len(flat.Sessions) != 2 {
		t.Fatalf("sessions must include shared: %+v", flat.Sessions)
	}
	foundShared := false
	for _, row := range flat.Sessions {
		if row.SessionID == shared.String() && row.Shared {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("shared row missing/unmarked: %+v", flat.Sessions)
	}
}

// TestWorkIAPinsHideInvisibleSessions closes the leak the A-axis review found:
// list filters a pin whose session became invisible, but the 409 conflict body
// and the reorder's "must contain every pin" rule still saw the unfiltered set.
func TestWorkIAPinsHideInvisibleSessions(t *testing.T) {
	api, st, tenant, accountID, botID, fa := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	shown := createWorkIASession(t, st, tenant, accountID, botID, "shown")
	hidden := createWorkIASession(t, st, tenant, accountID, botID, "hidden")

	for _, id := range []uuid.UUID{shown, hidden} {
		if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/"+id.String(), tenant, nil, nil); code != http.StatusOK {
			t.Fatalf("pin %s = %d", id, code)
		}
	}

	// `hidden` loses visibility (its share was revoked).
	fa.visibleAll = false
	fa.visible = access.VisibleResult{
		IDs:      []string{shown.String()},
		Scope:    access.ScopeTenant,
		Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: access.KeySessionPin, Scope: access.ScopeTenant},
	}

	var list struct {
		Pins []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/session-pins", tenant, nil, &list); code != http.StatusOK {
		t.Fatalf("pins = %d", code)
	}
	if len(list.Pins) != 1 || list.Pins[0].SessionID != shown.String() {
		t.Fatalf("list leaked an invisible pin: %+v", list.Pins)
	}

	// The visible subset alone must reorder successfully: the server appends the
	// stranded pin instead of demanding it from a client that cannot see it.
	var reordered struct {
		SortVersion int64 `json:"sortVersion"`
		Pins        []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/order", tenant,
		map[string]any{"sessionIds": []string{shown.String()}, "sortVersion": 2}, &reordered); code != http.StatusOK {
		t.Fatalf("reorder of the visible subset = %d (the stranded pin deadlocks the order)", code)
	}
	for _, pin := range reordered.Pins {
		if pin.SessionID == hidden.String() {
			t.Fatalf("reorder answer leaked the invisible pin: %+v", reordered.Pins)
		}
	}
	if reordered.Pins[0].SessionID != shown.String() {
		t.Fatalf("visible pin did not take the top slot: %+v", reordered.Pins)
	}

	// A stale version still conflicts, but the conflict body must not name the
	// invisible session.
	var conflict struct {
		Code        string `json:"code"`
		SortVersion int64  `json:"sortVersion"`
		Pins        []struct {
			SessionID string `json:"sessionId"`
		} `json:"pins"`
	}
	code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/session-pins/order", tenant,
		map[string]any{"sessionIds": []string{shown.String()}, "sortVersion": 1}, &conflict)
	if code != http.StatusConflict {
		t.Fatalf("stale reorder = %d", code)
	}
	if conflict.Code != "pin_version_conflict" {
		t.Fatalf("conflict code = %q", conflict.Code)
	}
	for _, pin := range conflict.Pins {
		if pin.SessionID == hidden.String() {
			t.Fatalf("conflict body leaked the invisible pin: %+v", conflict.Pins)
		}
	}
}

// TestWorkIAProjectReadDoesNotRevealUnreadableSessions closes the second leak:
// project.read is a tenant-scope key, so its detail answer must not list sessions
// the caller cannot read through `session.read`.
func TestWorkIAProjectReadDoesNotRevealUnreadableSessions(t *testing.T) {
	api, st, tenant, accountID, botID, fa := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	shown := createWorkIASession(t, st, tenant, accountID, botID, "shown")
	hidden := createWorkIASession(t, st, tenant, accountID, botID, "hidden")
	var created struct {
		Project struct {
			ProjectID string `json:"projectId"`
		} `json:"project"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "只读项目", "memberBotIds": []string{botID}}, &created); code != http.StatusCreated {
		t.Fatalf("create project = %d", code)
	}
	projectID, err := uuid.Parse(created.Project.ProjectID)
	if err != nil {
		t.Fatalf("project id %q: %v", created.Project.ProjectID, err)
	}

	for _, id := range []uuid.UUID{shown, hidden} {
		if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+projectID.String()+"/sessions", tenant,
			map[string]any{"sessionId": id.String()}, nil); code != http.StatusCreated {
			t.Fatalf("link %s = %d", id, code)
		}
	}

	// The caller keeps project.read but loses read on one of the sessions.
	fa.visibleAll = false
	fa.visible = access.VisibleResult{
		IDs:      []string{shown.String()},
		Scope:    access.ScopeTenant,
		Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: access.KeySessionRead, Scope: access.ScopeTenant},
	}

	var detail struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID.String(), tenant, nil, &detail); code != http.StatusOK {
		t.Fatalf("project detail = %d", code)
	}
	if len(detail.Sessions) != 1 || detail.Sessions[0].SessionID != shown.String() {
		t.Fatalf("project detail revealed an unreadable session: %+v", detail.Sessions)
	}

	// The sibling list route is a second door to the same rows; filtering the
	// detail alone would leave it open.
	var linked struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects/"+projectID.String()+"/sessions", tenant, nil, &linked); code != http.StatusOK {
		t.Fatalf("project sessions = %d", code)
	}
	if len(linked.Sessions) != 1 || linked.Sessions[0].SessionID != shown.String() {
		t.Fatalf("project sessions route revealed an unreadable session: %+v", linked.Sessions)
	}
}

// TestWorkIAProjectLinkRequiresReadableSession closes #305: the project-side
// write paths authorized project.manage only, so a caller could link, unlink or
// create from a session it cannot read. Every entry point must pass the same
// session.read relation gate as the session-side routes, before any write.
func TestWorkIAProjectLinkRequiresReadableSession(t *testing.T) {
	api, st, tenant, accountID, botID, fa := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	readable := createWorkIASession(t, st, tenant, accountID, botID, "readable")
	hidden := createWorkIASession(t, st, tenant, accountID, botID, "hidden")

	// One project must stay empty after the refused link; another seeds the
	// existing link that the refused unlink must preserve.
	linkTarget, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "link-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	unlinkTarget, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "unlink-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, unlinkTarget.ProjectID, hidden, false); err != nil {
		t.Fatal(err)
	}

	// The access seam now refuses every session-scoped key on `hidden`, exactly
	// as the engine denies a session with no satisfying relation.
	fa.deniedSessionIDs = map[string]bool{hidden.String(): true}

	var forbidden map[string]any
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+linkTarget.ProjectID.String()+"/sessions", tenant,
		map[string]any{"sessionId": hidden.String(), "addMember": true}, &forbidden); code != http.StatusForbidden {
		t.Fatalf("link unreadable session = %d, want 403", code)
	}
	if forbidden["code"] != "forbidden" || forbidden["requiredKey"] != access.KeySessionRead {
		t.Fatalf("link refusal = %+v", forbidden)
	}
	links, err := st.ListProjectSessions(ctx, tenant, linkTarget.ProjectID, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Fatalf("refused link wrote project_sessions: %+v", links)
	}
	members, err := st.ListProjectMembers(ctx, tenant, linkTarget.ProjectID, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 0 {
		t.Fatalf("refused addMember wrote project_members: %+v", members)
	}

	// A nonexistent session takes the same refusal shape: the caller must not
	// learn whether the id exists by comparing status or reason.
	missing := uuid.New()
	fa.deniedSessionIDs[missing.String()] = true
	var missingBody map[string]any
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+linkTarget.ProjectID.String()+"/sessions", tenant,
		map[string]any{"sessionId": missing.String()}, &missingBody); code != http.StatusForbidden {
		t.Fatalf("link nonexistent session = %d, want the unreadable refusal", code)
	}
	if missingBody["code"] != forbidden["code"] || missingBody["requiredKey"] != forbidden["requiredKey"] {
		t.Fatalf("nonexistent refusal differs from unreadable: %+v vs %+v", missingBody, forbidden)
	}
	if links, err = st.ListProjectSessions(ctx, tenant, linkTarget.ProjectID, 500); err != nil || len(links) != 0 {
		t.Fatalf("refused nonexistent link wrote rows: %+v err=%v", links, err)
	}

	// Unlink is the same write: the existing association must survive.
	var unlinkDenied map[string]any
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/projects/"+unlinkTarget.ProjectID.String()+"/sessions/"+hidden.String(), tenant, nil, &unlinkDenied); code != http.StatusForbidden {
		t.Fatalf("unlink unreadable session = %d, want 403", code)
	}
	if unlinkDenied["code"] != "forbidden" || unlinkDenied["requiredKey"] != access.KeySessionRead {
		t.Fatalf("unlink refusal = %+v", unlinkDenied)
	}
	kept, err := st.ListProjectSessions(ctx, tenant, unlinkTarget.ProjectID, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0].SessionID != hidden {
		t.Fatalf("refused unlink removed the association: %+v", kept)
	}

	// Create-from-source must refuse before the transaction, leaving no project.
	before, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil {
		t.Fatal(err)
	}
	var createDenied map[string]any
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "from-hidden", "sessionId": hidden.String()}, &createDenied); code != http.StatusForbidden {
		t.Fatalf("create from unreadable session = %d, want 403", code)
	}
	if createDenied["code"] != "forbidden" || createDenied["requiredKey"] != access.KeySessionRead {
		t.Fatalf("create refusal = %+v", createDenied)
	}
	after, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("refused create wrote a project: before=%d after=%d", len(before), len(after))
	}

	// Restoring visibility lets the previously refused association succeed, and
	// the old success paths and response shapes stay intact.
	delete(fa.deniedSessionIDs, hidden.String())
	var restoredLink struct {
		ProjectID string `json:"projectId"`
		SessionID string `json:"sessionId"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+linkTarget.ProjectID.String()+"/sessions", tenant,
		map[string]any{"sessionId": hidden.String()}, &restoredLink); code != http.StatusCreated {
		t.Fatalf("link restored session = %d, want 201", code)
	}
	if restoredLink.ProjectID != linkTarget.ProjectID.String() || restoredLink.SessionID != hidden.String() {
		t.Fatalf("restored link response shape = %+v", restoredLink)
	}
	restoredLinks, err := st.ListProjectSessions(ctx, tenant, linkTarget.ProjectID, 500)
	if err != nil || len(restoredLinks) != 1 || restoredLinks[0].SessionID != hidden {
		t.Fatalf("restored link row = %+v err=%v", restoredLinks, err)
	}
	var restoredUnlink struct {
		ProjectID string `json:"projectId"`
		SessionID string `json:"sessionId"`
		Removed   bool   `json:"removed"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/projects/"+unlinkTarget.ProjectID.String()+"/sessions/"+hidden.String(), tenant, nil, &restoredUnlink); code != http.StatusOK {
		t.Fatalf("unlink restored session = %d, want 200", code)
	}
	if restoredUnlink.ProjectID != unlinkTarget.ProjectID.String() || restoredUnlink.SessionID != hidden.String() || !restoredUnlink.Removed {
		t.Fatalf("restored unlink response shape = %+v", restoredUnlink)
	}
	if restored, err := st.ListProjectSessions(ctx, tenant, unlinkTarget.ProjectID, 500); err != nil || len(restored) != 0 {
		t.Fatalf("restored unlink left associations: %+v err=%v", restored, err)
	}
	var linked struct {
		ProjectID string `json:"projectId"`
		SessionID string `json:"sessionId"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects/"+linkTarget.ProjectID.String()+"/sessions", tenant,
		map[string]any{"sessionId": readable.String()}, &linked); code != http.StatusCreated {
		t.Fatalf("link readable session = %d, want 201", code)
	}
	if linked.ProjectID != linkTarget.ProjectID.String() || linked.SessionID != readable.String() {
		t.Fatalf("link response shape = %+v", linked)
	}
	var unlinked struct {
		ProjectID string `json:"projectId"`
		SessionID string `json:"sessionId"`
		Removed   bool   `json:"removed"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/projects/"+linkTarget.ProjectID.String()+"/sessions/"+readable.String(), tenant, nil, &unlinked); code != http.StatusOK {
		t.Fatalf("unlink readable session = %d, want 200", code)
	}
	if unlinked.ProjectID != linkTarget.ProjectID.String() || unlinked.SessionID != readable.String() || !unlinked.Removed {
		t.Fatalf("unlink response shape = %+v", unlinked)
	}
	var created struct {
		Project struct {
			ProjectID string `json:"projectId"`
		} `json:"project"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "from-readable", "sessionId": readable.String()}, &created); code != http.StatusCreated {
		t.Fatalf("create from readable session = %d, want 201", code)
	}
	createdProject, err := uuid.Parse(created.Project.ProjectID)
	if err != nil {
		t.Fatalf("created project id %q: %v", created.Project.ProjectID, err)
	}
	createdLinks, err := st.ListProjectSessions(ctx, tenant, createdProject, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(createdLinks) != 1 || createdLinks[0].SessionID != readable {
		t.Fatalf("readable create did not link its source: %+v", createdLinks)
	}
}

// TestWorkIAProjectLinkRealAuthorizerMissingMatchesUnreadable runs the same
// three project-side write paths through accesswire.Bridge and the real access
// Authorizer over SQLite instead of the fakeAccess seam. A session that exists
// but has no relation for the caller and a session that does not exist must be
// indistinguishable (same status and full body) and leave no write behind.
func TestWorkIAProjectLinkRealAuthorizerMissingMatchesUnreadable(t *testing.T) {
	api, st, tenant, accountID, botID, _ := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()

	readable := createWorkIASession(t, st, tenant, accountID, botID, "readable")

	otherAccount, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "other-" + tenant.String()[:8],
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "hidden-owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: otherAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherBot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "hidden-" + tenant.String()[:8], Name: "Hidden Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`), Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	hidden := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: hidden, BotID: otherBot.ID,
		AccountID: otherAccount.ID, CreatedByAccountID: otherAccount.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// The caller manages projects and can read its own session, but holds no
	// relation to the other account's existing session.
	for _, key := range []string{access.KeyProjectManage, access.KeySessionRead} {
		if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: accountID, PermissionKey: key, Scope: string(access.ScopeTenant),
			GrantedBy: accountID,
		}); err != nil {
			t.Fatalf("grant %s: %v", key, err)
		}
	}
	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	api.cfg.Access = bridge
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", tenant.String())
		principal := auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: accountID}
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	}))
	defer server.Close()

	linkTarget, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "real-link-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	unlinkTarget, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "real-unlink-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkProjectSession(ctx, tenant, unlinkTarget.ProjectID, hidden, false); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, payload any) (int, map[string]any) {
		t.Helper()
		var body map[string]any
		status := doJSON(t, server.Client(), method, server.URL+path, tenant, payload, &body)
		return status, body
	}
	missing := uuid.New()
	linkPath := "/v1/projects/" + linkTarget.ProjectID.String() + "/sessions"

	hiddenStatus, hiddenBody := do(http.MethodPost, linkPath, map[string]any{"sessionId": hidden.String(), "addMember": true})
	missingStatus, missingBody := do(http.MethodPost, linkPath, map[string]any{"sessionId": missing.String(), "addMember": true})
	if hiddenStatus != http.StatusForbidden {
		t.Fatalf("real authorizer link unreadable = %d body=%+v, want 403", hiddenStatus, hiddenBody)
	}
	if missingStatus != hiddenStatus || !reflect.DeepEqual(missingBody, hiddenBody) {
		t.Fatalf("link missing (%d %+v) differs from unreadable (%d %+v)", missingStatus, missingBody, hiddenStatus, hiddenBody)
	}
	if hiddenBody["code"] != "forbidden" || hiddenBody["requiredKey"] != access.KeySessionRead {
		t.Fatalf("real link refusal = %+v", hiddenBody)
	}
	links, err := st.ListProjectSessions(ctx, tenant, linkTarget.ProjectID, 500)
	if err != nil || len(links) != 0 {
		t.Fatalf("refused link wrote project_sessions: %+v err=%v", links, err)
	}
	members, err := st.ListProjectMembers(ctx, tenant, linkTarget.ProjectID, 500)
	if err != nil || len(members) != 0 {
		t.Fatalf("refused link wrote project_members: %+v err=%v", members, err)
	}

	unlinkPath := func(sessionID uuid.UUID) string {
		return "/v1/projects/" + unlinkTarget.ProjectID.String() + "/sessions/" + sessionID.String()
	}
	hiddenUnlinkStatus, hiddenUnlinkBody := do(http.MethodDelete, unlinkPath(hidden), nil)
	missingUnlinkStatus, missingUnlinkBody := do(http.MethodDelete, unlinkPath(missing), nil)
	if hiddenUnlinkStatus != http.StatusForbidden {
		t.Fatalf("real authorizer unlink unreadable = %d body=%+v, want 403", hiddenUnlinkStatus, hiddenUnlinkBody)
	}
	if missingUnlinkStatus != hiddenUnlinkStatus || !reflect.DeepEqual(missingUnlinkBody, hiddenUnlinkBody) {
		t.Fatalf("unlink missing (%d %+v) differs from unreadable (%d %+v)",
			missingUnlinkStatus, missingUnlinkBody, hiddenUnlinkStatus, hiddenUnlinkBody)
	}
	if hiddenUnlinkBody["requiredKey"] != access.KeySessionRead {
		t.Fatalf("real unlink refusal = %+v", hiddenUnlinkBody)
	}
	if kept, err := st.ListProjectSessions(ctx, tenant, unlinkTarget.ProjectID, 500); err != nil || len(kept) != 1 || kept[0].SessionID != hidden {
		t.Fatalf("refused unlink changed the association: %+v err=%v", kept, err)
	}

	before, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil {
		t.Fatal(err)
	}
	hiddenCreateStatus, hiddenCreateBody := do(http.MethodPost, "/v1/projects", map[string]any{"name": "real-from-hidden", "sessionId": hidden.String()})
	missingCreateStatus, missingCreateBody := do(http.MethodPost, "/v1/projects", map[string]any{"name": "real-from-missing", "sessionId": missing.String()})
	if hiddenCreateStatus != http.StatusForbidden {
		t.Fatalf("real authorizer create from unreadable = %d body=%+v, want 403", hiddenCreateStatus, hiddenCreateBody)
	}
	if missingCreateStatus != hiddenCreateStatus || !reflect.DeepEqual(missingCreateBody, hiddenCreateBody) {
		t.Fatalf("create missing (%d %+v) differs from unreadable (%d %+v)",
			missingCreateStatus, missingCreateBody, hiddenCreateStatus, hiddenCreateBody)
	}
	if hiddenCreateBody["requiredKey"] != access.KeySessionRead {
		t.Fatalf("real create refusal = %+v", hiddenCreateBody)
	}
	after, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil || len(after) != len(before) {
		t.Fatalf("refused create wrote a project: before=%d after=%d err=%v", len(before), len(after), err)
	}

	// Positive control: the readable session still links, unlinks and creates.
	linkStatus, linkBody := do(http.MethodPost, linkPath, map[string]any{"sessionId": readable.String()})
	if linkStatus != http.StatusCreated || linkBody["projectId"] != linkTarget.ProjectID.String() || linkBody["sessionId"] != readable.String() {
		t.Fatalf("real readable link = %d body=%+v, want 201", linkStatus, linkBody)
	}
	if linked, err := st.ListProjectSessions(ctx, tenant, linkTarget.ProjectID, 500); err != nil || len(linked) != 1 || linked[0].SessionID != readable {
		t.Fatalf("readable link row = %+v err=%v", linked, err)
	}
	unlinkStatus, unlinkBody := do(http.MethodDelete, "/v1/projects/"+linkTarget.ProjectID.String()+"/sessions/"+readable.String(), nil)
	if unlinkStatus != http.StatusOK || unlinkBody["projectId"] != linkTarget.ProjectID.String() ||
		unlinkBody["sessionId"] != readable.String() || unlinkBody["removed"] != true {
		t.Fatalf("real readable unlink = %d body=%+v, want 200", unlinkStatus, unlinkBody)
	}
	createStatus, createBody := do(http.MethodPost, "/v1/projects", map[string]any{"name": "real-from-readable", "sessionId": readable.String()})
	if createStatus != http.StatusCreated {
		t.Fatalf("real readable create = %d body=%+v, want 201", createStatus, createBody)
	}
	projectView, _ := createBody["project"].(map[string]any)
	projectIDRaw, _ := projectView["projectId"].(string)
	createdProjectID, err := uuid.Parse(projectIDRaw)
	if err != nil {
		t.Fatalf("real readable create projectId = %q err=%v", projectIDRaw, err)
	}
	if createdLink, err := st.ListProjectSessions(ctx, tenant, createdProjectID, 500); err != nil || len(createdLink) != 1 || createdLink[0].SessionID != readable {
		t.Fatalf("real readable create link = %+v err=%v", createdLink, err)
	}
}

// TestWorkIAProjectMemberRequiresReadableBot closes #311's bot.read follow-up:
// adding an explicit member (POST /v1/projects memberBotIds and
// POST /v1/projects/{id}/members) is a write on the named Bot's visibility.
// project.manage alone must not attach a Bot the caller cannot read; this runs
// accesswire.Bridge and the real access Authorizer over SQLite so the relation
// and key gates, the pre-write atomicity and the allowed path are all proven.
func TestWorkIAProjectMemberRequiresReadableBot(t *testing.T) {
	api, st, tenant, accountID, readableBotID, _ := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()

	otherAccount, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "member-other-" + tenant.String()[:8],
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "hidden-member-owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: otherAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	hiddenBot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "hidden-member-" + tenant.String()[:8], Name: "Hidden Member Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`), Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The readable Bot belongs to the caller; the hidden Bot belongs to another
	// account and the caller holds no relation on it.
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "bot", ResourceID: readableBotID,
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: accountID.String(), CreatedBy: accountID,
	}); err != nil {
		t.Fatal(err)
	}
	var botReadGrantID uuid.UUID
	for _, grant := range []struct{ key, scope string }{
		{access.KeyProjectManage, string(access.ScopeTenant)},
		{access.KeyBotRead, string(access.ScopeTenant)},
	} {
		record, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: accountID, PermissionKey: grant.key, Scope: grant.scope, GrantedBy: accountID,
		})
		if err != nil {
			t.Fatalf("grant %s: %v", grant.key, err)
		}
		if grant.key == access.KeyBotRead {
			botReadGrantID = record.ID
		}
	}

	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	api.cfg.Access = bridge
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", tenant.String())
		principal := auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: accountID}
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	}))
	defer server.Close()

	do := func(method, path string, payload any) (int, map[string]any) {
		t.Helper()
		var body map[string]any
		status := doJSON(t, server.Client(), method, server.URL+path, tenant, payload, &body)
		return status, body
	}
	target, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "member-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	memberPath := "/v1/projects/" + target.ProjectID.String() + "/members"

	// An existing unreadable Bot and a nonexistent Bot answer the same 403:
	// requiredKey=bot.read, no existence leak and no member row.
	hiddenStatus, hiddenBody := do(http.MethodPost, memberPath, map[string]any{"botId": hiddenBot.ID})
	missingID := "missing-member-" + tenant.String()[:8]
	missingStatus, missingBody := do(http.MethodPost, memberPath, map[string]any{"botId": missingID})
	if hiddenStatus != http.StatusForbidden {
		t.Fatalf("real authorizer add unreadable bot = %d body=%+v, want 403", hiddenStatus, hiddenBody)
	}
	if missingStatus != hiddenStatus || !reflect.DeepEqual(missingBody, hiddenBody) {
		t.Fatalf("add missing (%d %+v) differs from unreadable (%d %+v)",
			missingStatus, missingBody, hiddenStatus, hiddenBody)
	}
	if hiddenBody["code"] != "forbidden" ||
		hiddenBody["reason"] != string(access.ReasonMissingRelation) ||
		hiddenBody["requiredKey"] != access.KeyBotRead {
		t.Fatalf("real add-member refusal = %+v", hiddenBody)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, target.ProjectID, 500); err != nil || len(members) != 0 {
		t.Fatalf("refused member add wrote project_members: %+v err=%v", members, err)
	}

	// Create with memberBotIds is the same gate before the transaction: a
	// hidden Bot alone or mixed after a readable Bot refuses the whole create.
	before, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil {
		t.Fatal(err)
	}
	hiddenCreateStatus, hiddenCreateBody := do(http.MethodPost, "/v1/projects", map[string]any{
		"name": "hidden-member-project", "memberBotIds": []string{hiddenBot.ID},
	})
	mixedCreateStatus, mixedCreateBody := do(http.MethodPost, "/v1/projects", map[string]any{
		"name": "mixed-member-project", "memberBotIds": []string{readableBotID, hiddenBot.ID},
	})
	if hiddenCreateStatus != http.StatusForbidden {
		t.Fatalf("real authorizer create with hidden member = %d body=%+v, want 403", hiddenCreateStatus, hiddenCreateBody)
	}
	if mixedCreateStatus != hiddenCreateStatus || !reflect.DeepEqual(mixedCreateBody, hiddenCreateBody) {
		t.Fatalf("mixed member create (%d %+v) differs from hidden (%d %+v)",
			mixedCreateStatus, mixedCreateBody, hiddenCreateStatus, hiddenCreateBody)
	}
	if hiddenCreateBody["code"] != "forbidden" ||
		hiddenCreateBody["reason"] != string(access.ReasonMissingRelation) ||
		hiddenCreateBody["requiredKey"] != access.KeyBotRead {
		t.Fatalf("real create-member refusal = %+v", hiddenCreateBody)
	}
	after, err := st.ListProjects(ctx, tenant, true, 500)
	if err != nil || len(after) != len(before) {
		t.Fatalf("refused member create wrote a project: before=%d after=%d err=%v", len(before), len(after), err)
	}

	// Allowed: a readable Bot still creates a project with membership and is
	// added to an existing project, with the established 201 response shape.
	createStatus, createBody := do(http.MethodPost, "/v1/projects", map[string]any{
		"name": "readable-member-project", "memberBotIds": []string{readableBotID},
	})
	if createStatus != http.StatusCreated {
		t.Fatalf("real readable create with member = %d body=%+v, want 201", createStatus, createBody)
	}
	projectView, _ := createBody["project"].(map[string]any)
	createdRaw, _ := projectView["projectId"].(string)
	createdID, err := uuid.Parse(createdRaw)
	if err != nil {
		t.Fatalf("created project id %q: %v", createdRaw, err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, createdID, 500); err != nil ||
		len(members) != 1 || members[0].BotID != readableBotID {
		t.Fatalf("readable create member row = %+v err=%v", members, err)
	}
	addStatus, addBody := do(http.MethodPost, memberPath, map[string]any{"botId": readableBotID})
	if addStatus != http.StatusCreated ||
		addBody["projectId"] != target.ProjectID.String() || addBody["botId"] != readableBotID {
		t.Fatalf("real readable add member = %d body=%+v, want 201", addStatus, addBody)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, target.ProjectID, 500); err != nil ||
		len(members) != 1 || members[0].BotID != readableBotID {
		t.Fatalf("readable add member row = %+v err=%v", members, err)
	}

	// The key itself is required: without the bot.read grant the same readable
	// Bot is refused with missing_grant and the member set stays untouched.
	if err := st.DeletePermissionGrant(ctx, tenant, botReadGrantID); err != nil {
		t.Fatal(err)
	}
	noGrantStatus, noGrantBody := do(http.MethodPost, memberPath, map[string]any{"botId": readableBotID})
	if noGrantStatus != http.StatusForbidden ||
		noGrantBody["reason"] != string(access.ReasonMissingGrant) ||
		noGrantBody["requiredKey"] != access.KeyBotRead {
		t.Fatalf("add member without bot.read grant = %d body=%+v, want 403 missing_grant", noGrantStatus, noGrantBody)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, target.ProjectID, 500); err != nil ||
		len(members) != 1 || members[0].BotID != readableBotID {
		t.Fatalf("refused no-grant add changed members: %+v err=%v", members, err)
	}
}
