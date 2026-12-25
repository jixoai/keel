package harnessapi

// Project document projection tests (change keel-bash-modules, tasks C.1/C.4):
// the `?include=` extension of GET /v1/projects/{id}, over a real SQLite tenant.
//
// The tests pin the four properties the CLI depends on:
//
//   - a request without include keeps the historical document (project,
//     members, sessions, bots);
//   - a request with include carries exactly those sections, and the unknown
//     token is a 400 before a section is read;
//   - the board section is a state (board_disabled / unmapped), never a failed
//     section, and channelExists stays null without board.manage;
//   - a refused section fails the whole document with that section's code.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/store"
)

// TestProjectIncludeDocument exercises every include combination over one
// fixture: a project with one member, one visible session and no sandbox grant.
func TestProjectIncludeDocument(t *testing.T) {
	api, st, tenant, accountID, botID, _ := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	project, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "acme", Description: "release train",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, botID); err != nil {
		t.Fatalf("add member: %v", err)
	}
	sessionID := createWorkIASession(t, st, tenant, accountID, botID, "refund flow")
	if _, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, sessionID, false); err != nil {
		t.Fatalf("link session: %v", err)
	}
	path := "/v1/projects/" + project.ProjectID.String()

	var document map[string]json.RawMessage
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &document); code != http.StatusOK {
		t.Fatalf("bare detail = %d", code)
	}
	for _, section := range []string{"project", "members", "sessions", "bots"} {
		if _, present := document[section]; !present {
			t.Fatalf("the historical document lost %q: %v", section, keysOf(document))
		}
	}
	if _, present := document["sandboxes"]; present {
		t.Fatalf("the historical document gained a sandboxes section")
	}

	// Every section named: one document with all five. The map is reset first:
	// decoding into a populated map keeps keys the new body no longer carries.
	document = nil
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+path+"?include=members,sessions,sandboxes,board", tenant, nil, &document); code != http.StatusOK {
		t.Fatalf("include-all detail = %d", code)
	}
	for _, section := range []string{"project", "members", "sessions", "sandboxes", "board"} {
		if _, present := document[section]; !present {
			t.Fatalf("include-all document lost %q: %v", section, keysOf(document))
		}
	}
	if _, present := document["bots"]; present {
		t.Fatalf("an include document carried the historical bots projection")
	}
	var members []struct {
		BotID string `json:"botId"`
	}
	if err := json.Unmarshal(document["members"], &members); err != nil || len(members) != 1 || members[0].BotID != botID {
		t.Fatalf("members = %s / %v", document["members"], err)
	}
	var sessions []struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(document["sessions"], &sessions); err != nil || len(sessions) != 1 ||
		sessions[0].SessionID != sessionID.String() {
		t.Fatalf("sessions = %s / %v", document["sessions"], err)
	}
	// An empty section is an empty array, never null or an omitted key.
	for _, section := range []string{"sandboxes"} {
		if strings.TrimSpace(string(document[section])) != "[]" {
			t.Fatalf("%s = %s, want []", section, document[section])
		}
	}
	var board struct {
		Enabled       bool   `json:"enabled"`
		Mapped        bool   `json:"mapped"`
		ChannelPrefix string `json:"channelPrefix"`
		ChannelExists *bool  `json:"channelExists"`
		ChannelStatus string `json:"channelStatus"`
	}
	if err := json.Unmarshal(document["board"], &board); err != nil {
		t.Fatalf("board = %s / %v", document["board"], err)
	}
	// No BoardAvailable closure on this fixture: the module is off.
	if board.Enabled || board.Mapped || board.ChannelExists != nil || board.ChannelPrefix != "" {
		t.Fatalf("disabled board section = %+v", board)
	}
	if board.ChannelStatus != "board_disabled" {
		t.Fatalf("board channelStatus = %q, want board_disabled", board.ChannelStatus)
	}

	// One section only: a shell that needs just the grants.
	document = nil
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+path+"?include=sandboxes", tenant, nil, &document); code != http.StatusOK {
		t.Fatalf("include=sandboxes = %d", code)
	}
	if _, present := document["members"]; present {
		t.Fatalf("include=sandboxes carried members: %v", keysOf(document))
	}
	if _, present := document["sandboxes"]; !present {
		t.Fatalf("include=sandboxes lost the section: %v", keysOf(document))
	}

	// A repeated parameter is the same list; a duplicate token is not an error.
	document = nil
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+path+"?include=members&include=members", tenant, nil, &document); code != http.StatusOK {
		t.Fatalf("repeated include = %d", code)
	}
	if _, present := document["members"]; !present {
		t.Fatalf("repeated include lost members: %v", keysOf(document))
	}
}

// TestProjectIncludeRefusals pins the closed include vocabulary and the 404.
func TestProjectIncludeRefusals(t *testing.T) {
	api, st, tenant, _, _, _ := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "acme"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	path := "/v1/projects/" + project.ProjectID.String()

	for _, include := range []string{"bogus", "members,bogus", "members,", ",sessions"} {
		var body map[string]any
		code := doJSON(t, server.Client(), http.MethodGet, server.URL+path+"?include="+include, tenant, nil, &body)
		if code != http.StatusBadRequest {
			t.Fatalf("include=%q = %d, want 400 (%v)", include, code, body)
		}
		if body["code"] != "invalid_request" {
			t.Fatalf("include=%q body = %v", include, body)
		}
		fields, _ := body["fields"].([]any)
		if len(fields) != 1 {
			t.Fatalf("include=%q field errors = %v", include, body["fields"])
		}
		field, _ := fields[0].(map[string]any)
		if field["field"] != "include" || field["code"] != "invalid_include" {
			t.Fatalf("include=%q field = %v", include, field)
		}
	}

	// A missing project is still the project route's own 404.
	var body map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/projects/"+uuid.New().String()+"?include=members", tenant, nil, &body); code != http.StatusNotFound {
		t.Fatalf("missing project = %d %v", code, body)
	}
	if body["code"] != "project_not_found" {
		t.Fatalf("missing project body = %v", body)
	}
}

// TestProjectIncludeBoardStates pins the three board states against the real
// switch:
//
//   - module off: enabled=false, channelStatus=board_disabled, channelExists
//     null;
//   - module on, no mapping: enabled=true, mapped=false, channelStatus=unmapped,
//     channelExists null;
//   - board.manage held: channelExists is still null while no mapping exists,
//     because this route refuses to assert existence it never read.
func TestProjectIncludeBoardStates(t *testing.T) {
	api, st, tenant, accountID, botID, _ := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "acme"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	server := httptest.NewServer(api)
	defer server.Close()
	path := "/v1/projects/" + project.ProjectID.String() + "?include=board"

	readBoard := func() map[string]any {
		t.Helper()
		var document map[string]any
		if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &document); code != http.StatusOK {
			t.Fatalf("board include = %d", code)
		}
		board, ok := document["board"].(map[string]any)
		if !ok {
			t.Fatalf("board section = %v", document["board"])
		}
		return board
	}

	// Module off (no BoardAvailable closure).
	board := readBoard()
	if board["enabled"] != false || board["channelStatus"] != "board_disabled" || board["channelExists"] != nil {
		t.Fatalf("disabled board = %v", board)
	}

	// Module on.
	api.cfg.BoardAvailable = func(context.Context) bool { return true }
	board = readBoard()
	if board["enabled"] != true || board["mapped"] != false || board["channelStatus"] != "unmapped" ||
		board["channelPrefix"] != "" {
		t.Fatalf("enabled unmapped board = %v", board)
	}
	if board["channelExists"] != nil {
		t.Fatalf("an unmapped project asserted channel existence: %v", board["channelExists"])
	}

	// board.manage held: still null, because there is no stored prefix to
	// verify and this route makes no board call.
	if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
		TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
		SubjectID: accountID, PermissionKey: access.KeyBoardManage, Scope: string(access.ScopeTenant),
		GrantedBy: accountID,
	}); err != nil {
		t.Fatalf("grant board.manage: %v", err)
	}
	board = readBoard()
	if board["channelExists"] != nil {
		t.Fatalf("a manager saw an invented channelExists: %v", board["channelExists"])
	}
	_ = botID
}

// TestProjectIncludeArchivedProject pins that an archived project still answers
// its document: archiving changes the list, not the read.
func TestProjectIncludeArchivedProject(t *testing.T) {
	api, st, tenant, _, _, _ := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "acme"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := st.SetProjectArchived(ctx, tenant, project.ProjectID, true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	server := httptest.NewServer(api)
	defer server.Close()

	var document map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/projects/"+project.ProjectID.String()+"?include=members,sessions", tenant, nil, &document); code != http.StatusOK {
		t.Fatalf("archived detail = %d", code)
	}
	shown, _ := document["project"].(map[string]any)
	if shown["archivedAt"] == nil || shown["archivedAt"] == "" {
		t.Fatalf("archivedAt = %v", shown["archivedAt"])
	}

	// The list still hides it unless includeArchived is asked for.
	var page struct {
		Projects []map[string]any `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &page); code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if len(page.Projects) != 0 {
		t.Fatalf("an archived project appeared in the default list: %v", page.Projects)
	}
}

// TestProjectIncludePermissionDenial pins that the include extension keeps the
// route's accessgate refusal: project.read missing is 403 forbidden with the
// key, answered before any section is read.
func TestProjectIncludePermissionDenial(t *testing.T) {
	api, st, tenant, _, _, fa := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "acme"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	fb, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatalf("bridge: %v", err)
	}
	fa.decisions = map[string]access.Decision{
		access.KeyProjectRead: {
			Allow: false, Key: access.KeyProjectRead, Reason: access.ReasonMissingGrant, Scope: access.ScopeTenant,
		},
	}
	server := httptest.NewServer(api)
	defer server.Close()
	_ = fb

	var body map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/projects/"+project.ProjectID.String()+"?include=board", tenant, nil, &body); code != http.StatusForbidden {
		t.Fatalf("denied include = %d %v", code, body)
	}
	if body["code"] != "forbidden" || body["requiredKey"] != access.KeyProjectRead {
		t.Fatalf("accessgate refusal = %v", body)
	}
}

func keysOf(document map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(document))
	for key := range document {
		keys = append(keys, key)
	}
	return keys
}
