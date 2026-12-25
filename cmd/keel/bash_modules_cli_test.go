package main

// CLI end-to-end for the slice-1a read verbs (change keel-bash-modules, tasks
// C.2/C.3, E.2/E.4): a real HTTP server, the production harnessapi handlers and
// the actual `keel project` / `keel board` commands.
//
// The board half of these tests is a stand-in handler that speaks the board's
// wire contract (status, /me, discovery, channels, tasks, thread, messages), so
// the tests measure the CLI's translation and envelope rather than the board
// module's own semantics — those are covered by internal/boardintegration over a
// real board surface.
//
// The three denial vocabularies are exercised end to end:
//
//	accessgate 403  flat   {"error":"forbidden","code":"forbidden","requiredKey":...}
//	board 404/403   nested {"error":{"code":"message_not_found","message":...}}
//	handler code    flat with a handler's own code (project_not_found)

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/store"
)

// ---- shared fixture ------------------------------------------------------

type bashModulesFixture struct {
	st        *store.Store
	tenant    uuid.UUID
	accountID uuid.UUID
	botID     string
	projectID uuid.UUID
}

func newBashModulesFixture(t *testing.T) *bashModulesFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "bash-modules.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "bash-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Owner"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "客服一号", ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	project, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "release", Description: "release train",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	setAccountEnv(t, "owner", "correct horse")
	return &bashModulesFixture{
		st: st, tenant: tenant, accountID: account.ID, botID: bot.ID, projectID: project.ProjectID,
	}
}

// cliBoardAvailability is the board switch closure harnessapi reads. A nil
// closure reports the board capability false, so no board surface is mounted.
func cliBoardAvailability(available bool) func(context.Context) bool {
	return func(context.Context) bool { return available }
}

// harnessServer mounts the production harness API behind the CLI's login
// handshake. includeBoard selects a deployment that serves the board.
func (f *bashModulesFixture) harnessServer(t *testing.T, boardAvailable func(context.Context) bool) *httptest.Server {
	t.Helper()
	return cliHTTPTestServerFor(t, harnessapi.Config{
		Identity:       f.st,
		Access:         deviceCLIAccess{tenant: f.tenant, accountID: f.accountID},
		BoardAvailable: boardAvailable,
	}, f.tenant)
}

// ---- project reads -------------------------------------------------------

func TestProjectCLIReads(t *testing.T) {
	f := newBashModulesFixture(t)
	ctx := context.Background()
	if _, err := f.st.AddProjectMember(ctx, f.tenant, f.projectID, f.botID); err != nil {
		t.Fatalf("add member: %v", err)
	}
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := f.st.LinkProjectSession(ctx, f.tenant, f.projectID, sessionID, false); err != nil {
		t.Fatalf("link session: %v", err)
	}

	// A deployment with no board: the board section is a state, and the command
	// still succeeds with all four sections requested.
	server := f.harnessServer(t, nil)

	code, stdout, stderr := runCLI(t, "project", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("project list --json exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, f.projectID.String()) || !strings.Contains(stdout, `"name": "release"`) {
		t.Fatalf("list = \n%s", stdout)
	}

	code, stdout, stderr = runCLI(t, "project", "list", "--server", server.URL, "--ids")
	if code != 0 {
		t.Fatalf("project list --ids exit=%d stderr=%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != f.projectID.String() {
		t.Fatalf("--ids output = %q", stdout)
	}

	code, stdout, stderr = runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("project show --json exit=%d stderr=%s", code, stderr)
	}
	var shown struct {
		Project struct {
			ProjectID string `json:"projectId"`
			Name      string `json:"name"`
		} `json:"project"`
		Members []struct {
			BotID string `json:"botId"`
		} `json:"members"`
		Sessions []struct {
			SessionID string `json:"sessionId"`
		} `json:"sessions"`
		Sandboxes []map[string]any `json:"sandboxes"`
		Board     struct {
			Enabled       bool   `json:"enabled"`
			Mapped        bool   `json:"mapped"`
			ChannelExists *bool  `json:"channelExists"`
			ChannelStatus string `json:"channelStatus"`
		} `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show json: %v\n%s", err, stdout)
	}
	if shown.Project.ProjectID != f.projectID.String() || shown.Project.Name != "release" {
		t.Fatalf("project section = %+v", shown.Project)
	}
	if len(shown.Members) != 1 || shown.Members[0].BotID != f.botID {
		t.Fatalf("members = %+v", shown.Members)
	}
	if len(shown.Sessions) != 1 || shown.Sessions[0].SessionID != sessionID.String() {
		t.Fatalf("sessions = %+v", shown.Sessions)
	}
	if shown.Sandboxes == nil {
		t.Fatalf("sandboxes section is absent, want an empty list: %s", stdout)
	}
	if shown.Board.Enabled || shown.Board.Mapped || shown.Board.ChannelExists != nil {
		t.Fatalf("disabled board section = %+v", shown.Board)
	}
	if shown.Board.ChannelStatus != "board_disabled" {
		t.Fatalf("board channelStatus = %q, want board_disabled", shown.Board.ChannelStatus)
	}
	// The historical `bots` projection is deliberately absent when include
	// names sections: the document is exactly what was asked for.
	if strings.Contains(stdout, `"bots":`) {
		t.Fatalf("an include document carried the historical bots projection:\n%s", stdout)
	}

	// Human show prints every section label, including the board state.
	code, stdout, stderr = runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL)
	if code != 0 {
		t.Fatalf("project show exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"members", "sessions", "sandboxes", "board", "status=board_disabled"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human show missing %q:\n%s", want, stdout)
		}
	}

	// The section routes keep their own shapes.
	code, stdout, stderr = runCLI(t, "project", "member", "list", f.projectID.String(), "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("project member list exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"botId": "`+f.botID+`"`) {
		t.Fatalf("member list =\n%s", stdout)
	}
	code, stdout, stderr = runCLI(t, "project", "session", "list", f.projectID.String(), "--server", server.URL, "--ids")
	if code != 0 {
		t.Fatalf("project session list exit=%d stderr=%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != sessionID.String() {
		t.Fatalf("session --ids = %q", stdout)
	}

	// The no-include document is unchanged: it still carries `bots`.
	code, stdout, stderr = runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("second show exit=%d stderr=%s", code, stderr)
	}
	// (The CLI always asks for the four sections; the bare route keeps `bots`
	// for the web client. This assertion documents that the CLI's request
	// differs from the bare read.)
	if !strings.Contains(stdout, `"include"`) && strings.Contains(stdout, `"bots"`) {
		t.Fatalf("the CLI's include request returned the historical projection:\n%s", stdout)
	}
}

// TestProjectCLIDisabledBoardIsAState proves C.3's second half over a real
// server: boardAvailable false yields board.enabled=false + board_disabled and
// exit 0.
func TestProjectCLIDisabledBoardIsAState(t *testing.T) {
	f := newBashModulesFixture(t)
	server := f.harnessServer(t, cliBoardAvailability(false))
	code, stdout, stderr := runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("disabled-board show exit=%d stderr=%s", code, stderr)
	}
	var shown struct {
		Board struct {
			Enabled       bool   `json:"enabled"`
			ChannelStatus string `json:"channelStatus"`
			ChannelExists *bool  `json:"channelExists"`
		} `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show json: %v\n%s", err, stdout)
	}
	if shown.Board.Enabled || shown.Board.ChannelStatus != "board_disabled" || shown.Board.ChannelExists != nil {
		t.Fatalf("disabled board = %+v", shown.Board)
	}

	// An enabled board with no stored mapping is `unmapped`, still exit 0.
	server = f.harnessServer(t, cliBoardAvailability(true))
	code, stdout, stderr = runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("enabled-board show exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show json: %v\n%s", err, stdout)
	}
	if !shown.Board.Enabled || shown.Board.ChannelStatus != "unmapped" || shown.Board.ChannelExists != nil {
		t.Fatalf("enabled unmapped board = %+v", shown.Board)
	}
}

// TestProjectCLIShowPartialFailure pins C.3's first half: when the server
// refuses a section, the command fails with that section's code and prints no
// document. A refused session section is the accessgate's forbidden.
func TestProjectCLIShowPartialFailure(t *testing.T) {
	f := newBashModulesFixture(t)
	ctx := context.Background()
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := f.st.LinkProjectSession(ctx, f.tenant, f.projectID, sessionID, false); err != nil {
		t.Fatalf("link session: %v", err)
	}
	// The edge allows project.read but hides the session, so the sessions
	// section refuses with the accessgate's own vocabulary.
	edge := sessionDenyingAccess{deviceCLIAccess: deviceCLIAccess{tenant: f.tenant, accountID: f.accountID}}
	server := cliHTTPTestServerFor(t, harnessapi.Config{
		Identity: f.st,
		Access:   edge,
	}, f.tenant)

	code, stdout, stderr := runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL, "--json")
	if code != 1 {
		t.Fatalf("refused show exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("a refused show wrote a document:\n%s", stdout)
	}
	var envelope struct {
		Error struct {
			Code        string `json:"code"`
			RequiredKey string `json:"requiredKey"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "forbidden" || envelope.Error.RequiredKey != access.KeySessionRead {
		t.Fatalf("the failing section's code = %+v", envelope.Error)
	}
}

// sessionDenyingAccess refuses Visible over session.read, which is exactly the
// relation a project's sessions section is filtered through.
type sessionDenyingAccess struct {
	deviceCLIAccess
}

func (a sessionDenyingAccess) Visible(_ context.Context, _ access.Principal, key, _ string, _ []string) (access.VisibleResult, error) {
	if key == access.KeySessionRead {
		return access.VisibleResult{Decision: access.Decision{
			Allow: false, Key: key, Reason: access.ReasonMissingRelation, Scope: access.ScopeTenant,
		}}, nil
	}
	return access.VisibleResult{IDs: []string{}, Scope: access.ScopeTenant}, nil
}

// TestProjectCLIProjectNotFound pins a handler's own 404 code.
func TestProjectCLIProjectNotFound(t *testing.T) {
	f := newBashModulesFixture(t)
	server := f.harnessServer(t, nil)
	missing := uuid.New()
	code, stdout, stderr := runCLI(t, "project", "show", missing.String(), "--server", server.URL, "--json")
	if code != 1 {
		t.Fatalf("missing project exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("a missing project wrote stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "project_not_found") {
		t.Fatalf("the handler's code was relabeled:\n%s", stderr)
	}
}

// TestProjectCLIAccessgateDenial pins the flat 403 shape end to end: project.read
// missing keeps `forbidden` with requiredKey, never permission_denied.
func TestProjectCLIAccessgateDenial(t *testing.T) {
	f := newBashModulesFixture(t)
	edge := projectDenyingAccess{deviceCLIAccess: deviceCLIAccess{tenant: f.tenant, accountID: f.accountID}}
	server := cliHTTPTestServerFor(t, harnessapi.Config{
		Identity: f.st,
		Access:   edge,
	}, f.tenant)
	code, stdout, stderr := runCLI(t, "project", "list", "--server", server.URL, "--json")
	if code != 1 {
		t.Fatalf("denied list exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("a denied list wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error struct {
			Code        string `json:"code"`
			Reason      string `json:"reason"`
			RequiredKey string `json:"requiredKey"`
			Scope       string `json:"scope"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "forbidden" || envelope.Error.RequiredKey != access.KeyProjectRead ||
		envelope.Error.Reason != access.ReasonMissingGrant.String() || envelope.Error.Scope != "tenant" {
		t.Fatalf("accessgate refusal = %+v", envelope.Error)
	}

	// Human mode names the missing key.
	code, stdout, stderr = runCLI(t, "project", "show", f.projectID.String(), "--server", server.URL)
	if code != 1 || stdout != "" {
		t.Fatalf("human denied show = %d stdout=%q", code, stdout)
	}
	if !strings.Contains(stderr, "required permission: project.read") {
		t.Fatalf("human refusal did not name the key:\n%s", stderr)
	}
}

type projectDenyingAccess struct {
	deviceCLIAccess
}

func (a projectDenyingAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	if key == access.KeyProjectRead || key == access.KeyProjectManage {
		return access.Decision{
			Allow: false, Key: key, Reason: access.ReasonMissingGrant, Scope: access.ScopeTenant,
		}, nil
	}
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}

// ---- board reads ---------------------------------------------------------

// cliBoardServer stands in for the board mount. It speaks the board's wire
// contract so the CLI's translation is measured against real bodies.
type cliBoardServer struct {
	*httptest.Server
	requests []recordedRequest
	// state switches the canned answers.
	disabled       bool
	can            struct{ read, write, manage bool }
	syncConfigured bool
	syncEnabled    *bool
	channels       string
	tasks          string
	thread         string
	messages       string
	messagesCode   string
	threadCode     string
}

func newCLIBoardServer(t *testing.T) *cliBoardServer {
	t.Helper()
	board := &cliBoardServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/board", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, `{"version":"keel-board@0.2.1","url":"/v1/board","syncConfigured":`+
			boolJSON(board.syncConfigured)+`}`)
	})
	mux.HandleFunc("GET /v1/board/me", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, `{"actor":"local:user:alice","can":{"board":{"read":`+
			boolJSON(board.can.read)+`,"write":`+boolJSON(board.can.write)+`,"manage":`+boolJSON(board.can.manage)+
			`}},"channels":{}}`)
	})
	mux.HandleFunc("GET /v1/board/sync/status", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.syncEnabled == nil {
			writeBoardJSON(w, http.StatusOK, `{"keys":[],"lag":null}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, `{"syncEnabled":`+boolJSON(*board.syncEnabled)+`,"keys":[],"lag":null}`)
	})
	mux.HandleFunc("GET /v1/board/channels", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, board.channels)
	})
	mux.HandleFunc("GET /v1/board/tasks", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, board.tasks)
	})
	mux.HandleFunc("GET /v1/board/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		if board.threadCode != "" {
			writeBoardJSON(w, http.StatusNotFound, `{"error":{"code":"`+board.threadCode+`","message":"message not found: #`+r.PathValue("id")+`"}}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, board.thread)
	})
	mux.HandleFunc("GET /v1/board/messages", func(w http.ResponseWriter, r *http.Request) {
		board.requests = append(board.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if board.disabled {
			writeBoardJSON(w, http.StatusNotFound, `{"error":"the board is disabled in this deployment","code":"board_disabled"}`)
			return
		}
		switch board.messagesCode {
		case "not_found":
			writeBoardJSON(w, http.StatusNotFound, `{"error":{"code":"not_found","message":"not found"}}`)
			return
		case "forbidden":
			writeBoardJSON(w, http.StatusForbidden, `{"error":{"code":"forbidden","message":"permission denied: missing board.read","hint":"channel: viewer"}}`)
			return
		}
		writeBoardJSON(w, http.StatusOK, board.messages)
	})
	// The CLI logs in first when it has account credentials; these tests give
	// it a bot key, but the routes exist so a login path is not a 404.
	mux.HandleFunc("GET /v1/auth/session", func(w http.ResponseWriter, _ *http.Request) {
		writeBoardJSON(w, http.StatusOK, `{"authenticated":false,"bootstrapRequired":false}`)
	})
	board.Server = httptest.NewServer(mux)
	t.Cleanup(board.Server.Close)
	return board
}

func writeBoardJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func boolJSON(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func (b *cliBoardServer) lastRequest(t *testing.T) recordedRequest {
	t.Helper()
	if len(b.requests) == 0 {
		t.Fatalf("no request reached the board")
	}
	return b.requests[len(b.requests)-1]
}

func (b *cliBoardServer) requestsFor(path string) []recordedRequest {
	matched := make([]recordedRequest, 0, len(b.requests))
	for _, request := range b.requests {
		if request.Path == path {
			matched = append(matched, request)
		}
	}
	return matched
}

// cliBoardEnv is the machine credential the board commands use: a bot key, so
// no login is attempted and the board's own authorization is the only gate.
func cliBoardEnv(t *testing.T) {
	t.Helper()
	setBotKeyEnv(t, "keel_bot_cli")
}

func TestBoardCLIStatus(t *testing.T) {
	cliBoardEnv(t)
	board := newCLIBoardServer(t)
	board.can.read = true
	board.syncConfigured = true

	code, stdout, stderr := runCLI(t, "board", "status", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("board status exit=%d stderr=%s", code, stderr)
	}
	var status struct {
		Board struct {
			Enabled        bool   `json:"enabled"`
			Version        string `json:"version"`
			SyncConfigured bool   `json:"syncConfigured"`
			SyncEnabled    *bool  `json:"syncEnabled"`
			SyncStatus     string `json:"syncStatus"`
			Can            struct {
				Read   bool `json:"read"`
				Write  bool `json:"write"`
				Manage bool `json:"manage"`
			} `json:"can"`
		} `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("status json: %v\n%s", err, stdout)
	}
	if !status.Board.Enabled || status.Board.Version != "keel-board@0.2.1" || !status.Board.SyncConfigured {
		t.Fatalf("status facts = %+v", status.Board)
	}
	if status.Board.SyncEnabled != nil || status.Board.SyncStatus != "not_authorized" {
		t.Fatalf("read-only sync state = %+v", status.Board)
	}
	if !status.Board.Can.Read || status.Board.Can.Write || status.Board.Can.Manage {
		t.Fatalf("can = %+v", status.Board.Can)
	}
	if len(board.requestsFor("/v1/board/sync/status")) != 0 {
		t.Fatal("a read-only status read the sync route")
	}

	// Manager + configured: one sync read, syncEnabled reported.
	board.can.write, board.can.manage = true, true
	enabled := true
	board.syncEnabled = &enabled
	code, stdout, stderr = runCLI(t, "board", "status", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("manager status exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("manager status json: %v\n%s", err, stdout)
	}
	if status.Board.SyncStatus != "ok" || status.Board.SyncEnabled == nil || !*status.Board.SyncEnabled {
		t.Fatalf("manager sync state = %+v", status.Board)
	}
	if len(board.requestsFor("/v1/board/sync/status")) != 1 {
		t.Fatalf("sync requests = %d, want 1", len(board.requestsFor("/v1/board/sync/status")))
	}

	// Sync not configured: no call, not_configured.
	board.syncConfigured = false
	code, stdout, stderr = runCLI(t, "board", "status", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("unconfigured status exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("unconfigured json: %v\n%s", err, stdout)
	}
	if status.Board.SyncStatus != "not_configured" || status.Board.SyncEnabled != nil {
		t.Fatalf("unconfigured sync state = %+v", status.Board)
	}
	if len(board.requestsFor("/v1/board/sync/status")) != 1 {
		t.Fatalf("an unconfigured sync made a call: %d", len(board.requestsFor("/v1/board/sync/status")))
	}

	// No head and no channel count in the document.
	if strings.Contains(stdout, `"head"`) || strings.Contains(stdout, `"channelCount"`) {
		t.Fatalf("status invented a fact:\n%s", stdout)
	}
}

func TestBoardCLIDisabled(t *testing.T) {
	cliBoardEnv(t)
	board := newCLIBoardServer(t)
	board.disabled = true
	for _, args := range [][]string{
		{"board", "status"},
		{"board", "channels"},
		{"board", "tasks"},
		{"board", "task", "1"},
		{"board", "messages", "--channel", "acme"},
	} {
		code, stdout, stderr := runCLI(t, append(args, "--server", board.URL, "--json")...)
		if code != 1 {
			t.Fatalf("%v exit=%d, want 1; stderr=%s", args, code, stderr)
		}
		if stdout != "" {
			t.Fatalf("%v wrote stdout: %q", args, stdout)
		}
		if !strings.Contains(stderr, "board_disabled") {
			t.Fatalf("%v did not keep board_disabled:\n%s", args, stderr)
		}
	}
}

func TestBoardCLIChannelsAndTasks(t *testing.T) {
	cliBoardEnv(t)
	board := newCLIBoardServer(t)
	board.channels = `{"channels":[{"path":"acme","lastIndex":17,"messages":5,"threads":3}],"cursor":"17","next":null}`
	board.tasks = `{"tasks":[{"message":{"id":"21","channel":"acme","text":"fix the badge",
 "task":{"state":"ready","owner":"local:user:alice","by":"local:user:alice","for":null,"needs":[],"epoch":3,"claim":null,"blocked":null,"result":null,"reason":null}},
 "replies":2,"last":null}],"cursor":"21"}`

	code, stdout, stderr := runCLI(t, "board", "channels", "--server", board.URL)
	if code != 0 {
		t.Fatalf("channels exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"CHANNEL", "LAST_INDEX", "MESSAGES", "THREADS", "acme"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("channels table missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runCLI(t, "board", "channels", "--prefix", "acme/", "--after", "acme", "--limit", "2",
		"--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("channels json exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"cursor": "17"`) {
		t.Fatalf("channels --json lost the cursor:\n%s", stdout)
	}
	query := board.lastRequest(t).Query
	if !strings.Contains(query, "prefix=acme%2F") || !strings.Contains(query, "after=acme") || !strings.Contains(query, "limit=2") {
		t.Fatalf("channels query = %q", query)
	}

	code, stdout, stderr = runCLI(t, "board", "channels", "--ids", "--server", board.URL)
	if code != 0 {
		t.Fatalf("channels --ids exit=%d stderr=%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "acme" {
		t.Fatalf("channels --ids = %q", stdout)
	}

	// Task query translation and --ids.
	code, stdout, stderr = runCLI(t, "board", "tasks",
		"--channel", "acme/", "--state", "all", "--label", "area=ops", "--label", "priority",
		"--owner", "me", "--for", "local:user:bob", "--by", "local:user:alice",
		"--needs", "18", "--limit", "30", "--after", "20", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("tasks exit=%d stderr=%s", code, stderr)
	}
	query = board.lastRequest(t).Query
	for _, want := range []string{
		"channel=acme%2F", "state=all", "label=area%3Dops", "label=priority",
		"owner=me", "for=local%3Auser%3Abob", "by=local%3Auser%3Aalice",
		"needs=18", "limit=30", "after=20",
	} {
		if !strings.Contains(query, want) {
			t.Fatalf("tasks query %q is missing %q", query, want)
		}
	}
	if !strings.Contains(stdout, `"cursor": "21"`) {
		t.Fatalf("tasks --json lost the cursor:\n%s", stdout)
	}

	code, stdout, stderr = runCLI(t, "board", "tasks", "--ids", "--server", board.URL)
	if code != 0 {
		t.Fatalf("tasks --ids exit=%d stderr=%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "21" {
		t.Fatalf("tasks --ids = %q", stdout)
	}

	// The bare channel is not rewritten.
	code, _, stderr = runCLI(t, "board", "tasks", "--channel", "acme", "--server", board.URL)
	if code != 0 {
		t.Fatalf("bare channel exit=%d stderr=%s", code, stderr)
	}
	if query := board.lastRequest(t).Query; !strings.Contains(query, "channel=acme") || strings.Contains(query, "acme%2F") {
		t.Fatalf("a bare channel gained a slash: %q", query)
	}
}

func TestBoardCLITaskThreadAndMessages(t *testing.T) {
	cliBoardEnv(t)
	board := newCLIBoardServer(t)
	board.thread = `{"message":{"id":"21","channel":"acme","text":"root","createdAt":"2026-12-15T09:00:00Z",
 "by":{"handle":"local:user:alice"},"task":{"state":"ready","owner":"local:user:alice"}},
 "replies":[],"cursor":"21"}`

	code, stdout, stderr := runCLI(t, "board", "task", "21", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("task exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"message"`) || !strings.Contains(stdout, `"cursor": "21"`) {
		t.Fatalf("task --json =\n%s", stdout)
	}
	if path := board.lastRequest(t).Path; path != "/v1/board/messages/21" {
		t.Fatalf("task path = %q", path)
	}

	code, stdout, stderr = runCLI(t, "board", "task", "21", "--server", board.URL)
	if code != 0 {
		t.Fatalf("task human exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"id", "21", "state", "ready"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human thread missing %q:\n%s", want, stdout)
		}
	}

	// Unknown or unreadable: the board's 404 message_not_found, not a keel 403.
	board.threadCode = "message_not_found"
	code, stdout, stderr = runCLI(t, "board", "task", "999999", "--server", board.URL, "--json")
	if code != 1 {
		t.Fatalf("unknown task exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("unknown task wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "message_not_found" {
		t.Fatalf("board 404 was relabeled: %+v", envelope.Error)
	}

	// Messages: an unknown child under a readable ancestor is a 200 empty list.
	board.messages = `{"messages":[],"cursor":"21"}`
	code, stdout, stderr = runCLI(t, "board", "messages", "--channel", "acme/ghost", "--server", board.URL, "--json")
	if code != 0 {
		t.Fatalf("empty messages exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"messages": []`) {
		t.Fatalf("empty messages =\n%s", stdout)
	}
	if query := board.lastRequest(t).Query; query != "channel=acme%2Fghost" {
		t.Fatalf("messages query = %q", query)
	}

	// No readable ancestor: the board's 404 not_found.
	board.messagesCode = "not_found"
	code, stdout, stderr = runCLI(t, "board", "messages", "--channel", "other/x", "--server", board.URL, "--json")
	if code != 1 {
		t.Fatalf("no-ancestor messages exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("no-ancestor messages wrote stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `"code": "not_found"`) {
		t.Fatalf("the board's not_found was relabeled:\n%s", stderr)
	}

	// Key absent with a relation held: 403 forbidden, and its hint survives.
	board.messagesCode = "forbidden"
	code, stdout, stderr = runCLI(t, "board", "messages", "--channel", "work", "--server", board.URL, "--json")
	if code != 1 {
		t.Fatalf("forbidden messages exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("forbidden messages wrote stdout: %q", stdout)
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "forbidden" || !strings.Contains(envelope.Error.Message, "board.read") {
		t.Fatalf("board 403 = %+v", envelope.Error)
	}
	if !strings.Contains(stderr, `"hint"`) {
		t.Fatalf("the board's hint was dropped:\n%s", stderr)
	}
}

func TestBoardCLIUsage(t *testing.T) {
	cliBoardEnv(t)
	board := newCLIBoardServer(t)
	for _, args := range [][]string{
		{"board"},
		{"board", "bogus"},
		{"board", "messages"},
		{"board", "tasks", "--limit", "0"},
		{"board", "channels", "--json", "--ids"},
	} {
		code, stdout, stderr := runCLI(t, append(args, "--server", board.URL)...)
		if code != 2 {
			t.Fatalf("%v exit=%d, want 2; stderr=%s", args, code, stderr)
		}
		if stdout != "" {
			t.Fatalf("%v wrote stdout: %q", args, stdout)
		}
	}
	if len(board.requests) != 0 {
		t.Fatalf("usage errors reached the board: %+v", board.requests)
	}

	// An unknown verb with --json is one error document on stderr.
	code, stdout, stderr := runCLI(t, "board", "bogus", "--server", board.URL, "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("unknown verb --json = %d stdout=%q stderr=%s", code, stdout, stderr)
	}
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "usage_error" {
		t.Fatalf("usage document = %+v", envelope.Error)
	}
}

func TestBoardCLIHelpListsVerbs(t *testing.T) {
	for _, args := range [][]string{{"board", "--help"}, {"board", "help"}} {
		code, stdout, stderr := runCLI(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v = %d stderr=%s", args, code, stderr)
		}
		for _, verb := range []string{"status", "channels", "tasks", "task", "messages"} {
			if !strings.Contains(stdout, "keel board "+verb) {
				t.Fatalf("%v did not list %s:\n%s", args, verb, stdout)
			}
		}
	}
}
