package modulecli

// Slice-1a project and board command tests (change keel-bash-modules, tasks
// C.4 and D.6). A fake reader is the transport, so the tests measure the
// command's translation: which request it builds, which document it forwards,
// which envelope it renders, and which exit code it returns.

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// headerTokens asserts a tabwriter table's header: the writer pads with spaces,
// so the check is over the first line's whitespace-separated tokens, not a
// literal tab string.
func headerTokens(output string, want ...string) bool {
	first := output
	if index := strings.IndexByte(output, '\n'); index >= 0 {
		first = output[:index]
	}
	return strings.Join(strings.Fields(first), " ") == strings.Join(want, " ")
}

// ---- fakes ---------------------------------------------------------------

type fakeProjectReader struct {
	list         json.RawMessage
	show         json.RawMessage
	members      json.RawMessage
	sessions     json.RawMessage
	listErr      error
	showErr      error
	memberErr    error
	sessionErr   error
	listRequests []ProjectListRequest
	showRequests []ProjectShowRequest
	memberGot    []string
	sessionGot   []string
}

func (f *fakeProjectReader) ListProjects(_ context.Context, request ProjectListRequest) (json.RawMessage, error) {
	f.listRequests = append(f.listRequests, request)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func (f *fakeProjectReader) ShowProject(_ context.Context, request ProjectShowRequest) (json.RawMessage, error) {
	f.showRequests = append(f.showRequests, request)
	if f.showErr != nil {
		return nil, f.showErr
	}
	return f.show, nil
}

func (f *fakeProjectReader) ListProjectMembers(_ context.Context, projectID string) (json.RawMessage, error) {
	f.memberGot = append(f.memberGot, projectID)
	if f.memberErr != nil {
		return nil, f.memberErr
	}
	return f.members, nil
}

func (f *fakeProjectReader) ListProjectSessions(_ context.Context, projectID string) (json.RawMessage, error) {
	f.sessionGot = append(f.sessionGot, projectID)
	if f.sessionErr != nil {
		return nil, f.sessionErr
	}
	return f.sessions, nil
}

type fakeBoardReader struct {
	discovery    BoardDiscovery
	discoveryErr error
	me           BoardMe
	meErr        error
	syncStatus   json.RawMessage
	syncErr      error
	channels     json.RawMessage
	channelsErr  error
	tasks        json.RawMessage
	tasksErr     error
	thread       json.RawMessage
	threadErr    error
	messages     json.RawMessage
	messagesErr  error

	syncCalled   int
	channelReqs  []BoardChannelRequest
	taskReqs     []BoardTasksRequest
	threadReqs   []BoardThreadRequest
	messageReqs  []BoardMessagesRequest
	discoveryGot int
	meGot        int
}

func (f *fakeBoardReader) DiscoverBoard(context.Context) (BoardDiscovery, error) {
	f.discoveryGot++
	if f.discoveryErr != nil {
		return BoardDiscovery{}, f.discoveryErr
	}
	return f.discovery, nil
}

func (f *fakeBoardReader) BoardMe(context.Context) (BoardMe, error) {
	f.meGot++
	if f.meErr != nil {
		return BoardMe{}, f.meErr
	}
	return f.me, nil
}

func (f *fakeBoardReader) BoardSyncStatus(context.Context) (json.RawMessage, error) {
	f.syncCalled++
	if f.syncErr != nil {
		return nil, f.syncErr
	}
	return f.syncStatus, nil
}

func (f *fakeBoardReader) ListChannels(_ context.Context, request BoardChannelRequest) (json.RawMessage, error) {
	f.channelReqs = append(f.channelReqs, request)
	if f.channelsErr != nil {
		return nil, f.channelsErr
	}
	return f.channels, nil
}

func (f *fakeBoardReader) ListTasks(_ context.Context, request BoardTasksRequest) (json.RawMessage, error) {
	f.taskReqs = append(f.taskReqs, request)
	if f.tasksErr != nil {
		return nil, f.tasksErr
	}
	return f.tasks, nil
}

func (f *fakeBoardReader) ShowThread(_ context.Context, request BoardThreadRequest) (json.RawMessage, error) {
	f.threadReqs = append(f.threadReqs, request)
	if f.threadErr != nil {
		return nil, f.threadErr
	}
	return f.thread, nil
}

func (f *fakeBoardReader) ListMessages(_ context.Context, request BoardMessagesRequest) (json.RawMessage, error) {
	f.messageReqs = append(f.messageReqs, request)
	if f.messagesErr != nil {
		return nil, f.messagesErr
	}
	return f.messages, nil
}

func projectEnv(reader *fakeProjectReader) Env {
	return Env{
		DefaultServer: "127.0.0.1:13750",
		NewProject: func(string) (ProjectReader, error) {
			return reader, nil
		},
	}
}

func boardEnv(reader *fakeBoardReader) Env {
	return Env{
		DefaultServer: "127.0.0.1:13750",
		NewBoard: func(string) (BoardReader, error) {
			return reader, nil
		},
	}
}

func dispatchModule(t *testing.T, registry *Registry, module string, env Env, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := registry.Dispatch(context.Background(), module, args, env, IO{Stdout: &stdout, Stderr: &stderr})
	return code, stdout.String(), stderr.String()
}

// ---- project -------------------------------------------------------------

const projectListFixture = `{"projects":[
 {"projectId":"0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0001","name":"acme","description":"release train",
  "archivedAt":null,"createdAt":"2026-12-15T09:00:00Z","updatedAt":"2026-12-15T09:10:00Z"},
 {"projectId":"0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0002","name":"billing","description":"",
  "archivedAt":"2026-12-10T09:00:00Z","createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-10T09:00:00Z"}]}`

// TestProjectListFlagsAndSelectors proves the flags and selectors reach the
// reader and that --ids prints one id per line with no header.
func TestProjectListFlagsAndSelectors(t *testing.T) {
	reader := &fakeProjectReader{list: json.RawMessage(projectListFixture)}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "list")
	requireExit(t, code, ExitOK, stderr)
	if !headerTokens(stdout, "PROJECT", "NAME", "ARCHIVED", "UPDATED") {
		t.Fatalf("human project table is missing the header:\n%s", stdout)
	}
	if !strings.Contains(stdout, "acme") || !strings.Contains(stdout, "billing") {
		t.Fatalf("human project table is missing rows:\n%s", stdout)
	}

	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "list", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0001\n0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0002\n" {
		t.Fatalf("--ids output = %q", stdout)
	}

	code, _, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "list", "--include-archived")
	requireExit(t, code, ExitOK, stderr)
	if len(reader.listRequests) != 3 {
		t.Fatalf("list requests = %d, want 3", len(reader.listRequests))
	}
	if reader.listRequests[2].IncludeArchived != true || reader.listRequests[0].IncludeArchived != false {
		t.Fatalf("includeArchived was not translated: %+v", reader.listRequests)
	}
}

// TestProjectListEmptyIsAnEmptyDocument pins the honest empty state: a JSON
// list is {"projects":[]}, and an empty server body is the same, never null.
func TestProjectListEmpty(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	reader := &fakeProjectReader{list: json.RawMessage(`{"projects":[]}`)}
	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	compareGolden(t, "project_list_empty.json", stdout)

	// A 2xx with no body is "no rows", not a broken document.
	reader = &fakeProjectReader{}
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	var decoded struct {
		Projects []any `json:"projects"`
	}
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil || decoded.Projects == nil {
		t.Fatalf("an empty body did not become {\"projects\":[]}: %v %s", err, stdout)
	}

	code, stdout, _ = dispatchModule(t, registry, "project", projectEnv(reader), "list")
	if code != ExitOK || !strings.Contains(stdout, "no projects") {
		t.Fatalf("human empty list = %d %q", code, stdout)
	}
}

// TestProjectShowRequestsEverySection pins the one-request composition: the
// include set is exactly members,sessions,sandboxes,board, and the document is
// forwarded unchanged in --json mode.
func TestProjectShowRequestsEverySection(t *testing.T) {
	document := json.RawMessage(`{"project":{"projectId":"p-1","name":"acme","description":"d","archivedAt":null,"createdAt":"2026-12-15T09:00:00Z","updatedAt":"2026-12-15T09:10:00Z"},
 "members":[],"sessions":[],"sandboxes":[],
 "board":{"enabled":true,"mapped":false,"channelPrefix":"","channelExists":null,"channelStatus":"unmapped"}}`)
	reader := &fakeProjectReader{show: document}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	if len(reader.showRequests) != 1 {
		t.Fatalf("show requests = %d, want 1", len(reader.showRequests))
	}
	request := reader.showRequests[0]
	if request.ProjectID != "p-1" {
		t.Fatalf("show project = %q", request.ProjectID)
	}
	if strings.Join(request.Include, ",") != "members,sessions,sandboxes,board" {
		t.Fatalf("include = %v", request.Include)
	}
	if !strings.Contains(stdout, `"board"`) || !strings.Contains(stdout, `"channelStatus": "unmapped"`) {
		t.Fatalf("show --json did not forward the board section:\n%s", stdout)
	}
	if !strings.Contains(stdout, `"projectId": "p-1"`) {
		t.Fatalf("show --json lost the project section:\n%s", stdout)
	}

	// Human mode names every section, including the board state.
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"project", "p-1", "members", "sessions", "sandboxes", "board", "status=unmapped"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human show missing %q:\n%s", want, stdout)
		}
	}
}

// TestProjectShowDisabledBoardIsAState pins task C.3's second half: a disabled
// board arrives as board.enabled=false + board_disabled, and the command
// succeeds. It is a state, not a failed section.
func TestProjectShowDisabledBoardIsAState(t *testing.T) {
	document := json.RawMessage(`{"project":{"projectId":"p-1","name":"acme","description":"","archivedAt":null,"createdAt":"2026-12-15T09:00:00Z","updatedAt":"2026-12-15T09:10:00Z"},
 "members":[],"sessions":[],"sandboxes":[],
 "board":{"enabled":false,"mapped":false,"channelPrefix":"","channelExists":null,"channelStatus":"board_disabled"}}`)
	reader := &fakeProjectReader{show: document}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, `"enabled": false`) || !strings.Contains(stdout, `"channelStatus": "board_disabled"`) {
		t.Fatalf("disabled board document =\n%s", stdout)
	}

	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, "enabled=no") || !strings.Contains(stdout, "status=board_disabled") {
		t.Fatalf("human disabled board =\n%s", stdout)
	}
}

// TestProjectShowNeverRendersAHalfDocument pins C.3: a section the server
// refused fails the command with that section's code, and a section the server
// omitted reads as "not included" rather than as an empty one.
func TestProjectShowNeverRendersAHalfDocument(t *testing.T) {
	registry := New(ReadOnlyCommands()...)

	// The sandbox section failed server-side; the document never arrived.
	reader := &fakeProjectReader{showErr: &Error{
		Code: "project_sandbox_not_found", Message: "sandbox is not granted to the project",
	}}
	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("a failed show wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "project_sandbox_not_found" {
		t.Fatalf("the failing section's code was relabeled: %+v", envelope.Error)
	}

	// A narrowed document (members only) must not read as a complete one.
	narrow := json.RawMessage(`{"project":{"projectId":"p-1","name":"acme","description":"","archivedAt":null,"createdAt":"2026-12-15T09:00:00Z","updatedAt":"2026-12-15T09:10:00Z"},
 "members":[]}`)
	reader = &fakeProjectReader{show: narrow}
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, "sessions") || !strings.Contains(stdout, "not included") {
		t.Fatalf("a narrowed document read as complete:\n%s", stdout)
	}

	// A document with no project section at all is a broken answer.
	reader = &fakeProjectReader{show: json.RawMessage(`{"members":[]}`)}
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-1", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" || !strings.Contains(stderr, "no project section") {
		t.Fatalf("a document without a project = %d stdout=%q stderr=%s", code, stdout, stderr)
	}
}

// TestProjectMemberAndSessionLists pins the two-token grammar and both human
// tables.
func TestProjectMemberAndSessionLists(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	members := json.RawMessage(`{"members":[{"botId":"bot-a","createdAt":"2026-12-15T09:00:00Z",
 "bot":{"id":"bot-a","name":"客服一号","title":"客服专员"}}]}`)
	sessions := json.RawMessage(`{"sessions":[{"sessionId":"0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0003","linkedAt":"2026-12-15T09:05:00Z"}]}`)
	reader := &fakeProjectReader{members: members, sessions: sessions}

	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "member", "list", "p-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, `"botId": "bot-a"`) {
		t.Fatalf("member list --json =\n%s", stdout)
	}
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "member", "list", "p-1")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"bot-a", "客服一号", "客服专员"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human member list missing %q:\n%s", want, stdout)
		}
	}
	if !headerTokens(stdout, "BOT", "NAME", "TITLE") {
		t.Fatalf("human member table is missing the header:\n%s", stdout)
	}
	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "member", "list", "p-1", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "bot-a\n" {
		t.Fatalf("member --ids = %q", stdout)
	}

	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "session", "list", "p-1")
	requireExit(t, code, ExitOK, stderr)
	if !headerTokens(stdout, "SESSION", "LINKED") || !strings.Contains(stdout, "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0003") {
		t.Fatalf("human session list =\n%s", stdout)
	}
	if len(reader.memberGot) != 3 || len(reader.sessionGot) != 1 {
		t.Fatalf("reader calls: members=%d sessions=%d", len(reader.memberGot), len(reader.sessionGot))
	}
	for _, got := range reader.memberGot {
		if got != "p-1" {
			t.Fatalf("member list project = %q", got)
		}
	}

	// Empty members and sessions are honest empty tables.
	empty := &fakeProjectReader{
		members:  json.RawMessage(`{"members":[]}`),
		sessions: json.RawMessage(`{"sessions":[]}`),
	}
	code, stdout, _ = dispatchModule(t, registry, "project", projectEnv(empty), "member", "list", "p-1")
	if code != ExitOK || !strings.Contains(stdout, "no members") {
		t.Fatalf("empty member list = %d %q", code, stdout)
	}
	code, stdout, _ = dispatchModule(t, registry, "project", projectEnv(empty), "session", "list", "p-1")
	if code != ExitOK || !strings.Contains(stdout, "no sessions") {
		t.Fatalf("empty session list = %d %q", code, stdout)
	}
}

// TestProjectUsageErrors pins the pre-request refusals: no reader call and no
// stdout.
func TestProjectUsageErrors(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	reader := &fakeProjectReader{}
	cases := []struct {
		name string
		args []string
	}{
		{"list positional", []string{"list", "extra"}},
		{"list json and ids", []string{"list", "--json", "--ids"}},
		{"show without an id", []string{"show"}},
		{"show with two ids", []string{"show", "a", "b"}},
		{"member without list", []string{"member", "add", "p-1"}},
		{"member list without an id", []string{"member", "list"}},
		{"session without list", []string{"session", "remove", "p-1"}},
		{"session list without an id", []string{"session", "list"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), test.args...)
			requireExit(t, code, ExitUsage, stderr)
			if stdout != "" {
				t.Fatalf("usage error wrote stdout: %q", stdout)
			}
		})
	}
	if len(reader.listRequests)+len(reader.showRequests)+len(reader.memberGot)+len(reader.sessionGot) != 0 {
		t.Fatalf("usage errors reached the reader: %+v", reader)
	}
}

// TestProjectAccessgateDenialKeepsItsCode pins the "never relabel" rule for the
// project module: an accessgate 403 stays forbidden with requiredKey.
func TestProjectAccessgateDenialKeepsItsCode(t *testing.T) {
	refusal := &Error{
		Code: "forbidden", Message: "forbidden", RequiredKey: "project.read",
		Reason: "missing-key", Scope: "tenant",
	}
	reader := &fakeProjectReader{listErr: refusal}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "list", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("refused list wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "forbidden" || envelope.Error.RequiredKey != "project.read" ||
		envelope.Error.Reason != "missing-key" || envelope.Error.Scope != "tenant" {
		t.Fatalf("the accessgate vocabulary was rewritten: %+v", envelope.Error)
	}

	code, stdout, stderr = dispatchModule(t, registry, "project", projectEnv(reader), "list")
	requireExit(t, code, ExitFailure, stderr)
	if !strings.Contains(stderr, "keel: forbidden") || !strings.Contains(stderr, "required permission: project.read") {
		t.Fatalf("human refusal =\n%s", stderr)
	}
}

// TestProjectNotFound pins a handler 404: the code is the server's.
func TestProjectNotFound(t *testing.T) {
	reader := &fakeProjectReader{showErr: &Error{Code: "project_not_found", Message: "project not found"}}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatchModule(t, registry, "project", projectEnv(reader), "show", "p-ghost", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" || !strings.Contains(stderr, "project_not_found") {
		t.Fatalf("not-found show = %d stdout=%q stderr=%s", code, stdout, stderr)
	}
}

// ---- board ---------------------------------------------------------------

func readyBoardReader() *fakeBoardReader {
	me := BoardMe{}
	me.Can.Board.Read = true
	return &fakeBoardReader{
		discovery: BoardDiscovery{Version: "keel-board@0.2.1", SyncConfigured: true},
		me:        me,
	}
}

// TestBoardStatusSyncStates pins task D.1's three sync states and that no head
// or channel count is reported.
func TestBoardStatusSyncStates(t *testing.T) {
	registry := New(ReadOnlyCommands()...)

	// Read-only caller: syncConfigured is true but board.manage is absent, so
	// no sync call is made and syncEnabled stays null.
	readOnly := readyBoardReader()
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(readOnly), "status", "--json")
	requireExit(t, code, ExitOK, stderr)
	var readOnlyStatus struct {
		Board boardStatusDocument `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &readOnlyStatus); err != nil {
		t.Fatalf("status json: %v\n%s", err, stdout)
	}
	if readOnlyStatus.Board.SyncStatus != boardSyncStatusNotAuthorized || readOnlyStatus.Board.SyncEnabled != nil {
		t.Fatalf("read-only status = %+v", readOnlyStatus.Board)
	}
	if readOnly.syncCalled != 0 {
		t.Fatalf("a caller without board.manage made %d sync calls", readOnly.syncCalled)
	}
	if readOnlyStatus.Board.Version != "keel-board@0.2.1" || !readOnlyStatus.Board.SyncConfigured {
		t.Fatalf("discovery facts were not reported: %+v", readOnlyStatus.Board)
	}
	if !readOnlyStatus.Board.Can.Read || readOnlyStatus.Board.Can.Manage {
		t.Fatalf("can = %+v", readOnlyStatus.Board.Can)
	}
	if strings.Contains(stdout, `"head"`) || strings.Contains(stdout, `"channelCount"`) {
		t.Fatalf("status invented a head or a channel count:\n%s", stdout)
	}
	compareGolden(t, "board_status_read_only.json", stdout)

	// Manager + sync configured: one sync read supplies the switch.
	manager := readyBoardReader()
	manager.me.Can.Board.Write = true
	manager.me.Can.Board.Manage = true
	manager.syncStatus = json.RawMessage(`{"syncEnabled":true,"keys":[]}`)
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(manager), "status", "--json")
	requireExit(t, code, ExitOK, stderr)
	var managerStatus struct {
		Board boardStatusDocument `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &managerStatus); err != nil {
		t.Fatalf("manager status json: %v\n%s", err, stdout)
	}
	if managerStatus.Board.SyncStatus != boardSyncStatusOK || managerStatus.Board.SyncEnabled == nil || !*managerStatus.Board.SyncEnabled {
		t.Fatalf("manager status = %+v", managerStatus.Board)
	}
	if manager.syncCalled != 1 {
		t.Fatalf("manager sync calls = %d, want 1", manager.syncCalled)
	}

	// Sync not configured: no call, not_configured, null.
	unconfigured := readyBoardReader()
	unconfigured.me.Can.Board.Manage = true
	unconfigured.discovery.SyncConfigured = false
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(unconfigured), "status", "--json")
	requireExit(t, code, ExitOK, stderr)
	var unconfiguredStatus struct {
		Board boardStatusDocument `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &unconfiguredStatus); err != nil {
		t.Fatalf("unconfigured status json: %v\n%s", err, stdout)
	}
	if unconfiguredStatus.Board.SyncStatus != boardSyncStatusNotConfigured || unconfiguredStatus.Board.SyncEnabled != nil {
		t.Fatalf("unconfigured status = %+v", unconfiguredStatus.Board)
	}
	if unconfigured.syncCalled != 0 {
		t.Fatalf("an unconfigured sync made %d calls", unconfigured.syncCalled)
	}

	// Human status is key/value lines.
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(manager), "status")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"enabled", "version", "sync configured", "sync status", "can"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human status missing %q:\n%s", want, stdout)
		}
	}
}

// TestBoardStatusDisabledIsTheBoardsOwnRefusal pins task D.5's first state:
// a disabled board answers the board's own 404 board_disabled, and the command
// reports it as that code rather than inventing a keel one.
func TestBoardStatusDisabled(t *testing.T) {
	refusal := &Error{Code: "board_disabled", Message: "the board is disabled in this deployment"}
	reader := &fakeBoardReader{discoveryErr: refusal}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "status", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("disabled status wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "board_disabled" {
		t.Fatalf("disabled code = %+v", envelope.Error)
	}
	if reader.meGot != 0 {
		t.Fatalf("a disabled board still made %d /me calls", reader.meGot)
	}
}

// TestBoardChannelsTable pins the CHANNEL LAST_INDEX MESSAGES THREADS table and
// the pass-through of prefix/after/limit.
func TestBoardChannelsTable(t *testing.T) {
	document := json.RawMessage(`{"channels":[
 {"path":"acme","lastIndex":17,"messages":5,"threads":3},
 {"path":"acme/support","lastIndex":9,"messages":2,"threads":1}],"cursor":"17","next":null}`)
	reader := &fakeBoardReader{channels: document}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "channels")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"CHANNEL", "LAST_INDEX", "MESSAGES", "THREADS", "acme/support"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("channels table missing %q:\n%s", want, stdout)
		}
	}
	compareGolden(t, "board_channels.txt", stdout)

	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "channels", "--json")
	requireExit(t, code, ExitOK, stderr)
	compareGolden(t, "board_channels.json", stdout)

	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "channels", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "acme\nacme/support\n" {
		t.Fatalf("channels --ids = %q", stdout)
	}

	code, _, stderr = dispatchModule(t, registry, "board", boardEnv(reader),
		"channels", "--prefix", "acme/", "--after", "acme", "--limit", "2")
	requireExit(t, code, ExitOK, stderr)
	if len(reader.channelReqs) != 4 {
		t.Fatalf("channel requests = %d, want 4", len(reader.channelReqs))
	}
	request := reader.channelReqs[3]
	if request.Prefix != "acme/" || request.After != "acme" || request.Limit != 2 {
		t.Fatalf("channel request = %+v", request)
	}
}

// TestBoardTasksQueryTranslation pins every filter reaching the reader
// unchanged, including the channel's trailing slash (task D.3).
func TestBoardTasksQueryTranslation(t *testing.T) {
	document := json.RawMessage(`{"tasks":[{"message":{"id":"21","channel":"acme/support","text":"fix the badge",
 "task":{"state":"ready","owner":"local:user:alice","by":"local:user:alice","for":null,"needs":[],"epoch":3,"claim":null,"blocked":null,"result":null,"reason":null}},
 "replies":2,"last":null}],"cursor":"21"}`)
	reader := &fakeBoardReader{tasks: document}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader),
		"tasks",
		"--channel", "acme/",
		"--state", "all",
		"--label", "area=ops",
		"--label", "priority",
		"--owner", "me",
		"--for", "local:user:bob",
		"--by", "local:user:alice",
		"--needs", "18",
		"--limit", "30",
		"--after", "20")
	requireExit(t, code, ExitOK, stderr)
	if len(reader.taskReqs) != 1 {
		t.Fatalf("task requests = %d, want 1", len(reader.taskReqs))
	}
	request := reader.taskReqs[0]
	if request.Channel != "acme/" {
		t.Fatalf("channel lost its trailing slash: %q", request.Channel)
	}
	if request.State != "all" || request.Owner != "me" || request.For != "local:user:bob" ||
		request.By != "local:user:alice" || request.Needs != "18" || request.Limit != 30 || request.After != "20" {
		t.Fatalf("task request = %+v", request)
	}
	if strings.Join(request.Labels, "|") != "area=ops|priority" {
		t.Fatalf("labels = %v", request.Labels)
	}

	// A bare channel stays exact: the CLI never adds a slash.
	code, _, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "tasks", "--channel", "acme")
	requireExit(t, code, ExitOK, stderr)
	if reader.taskReqs[1].Channel != "acme" {
		t.Fatalf("bare channel was rewritten: %q", reader.taskReqs[1].Channel)
	}

	// --ids prints one task id per line, and the human table is
	// ID STATE CHANNEL OWNER TITLE.
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "tasks", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "21\n" {
		t.Fatalf("tasks --ids = %q", stdout)
	}
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "tasks")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"ID", "STATE", "CHANNEL", "OWNER", "TITLE", "ready", "acme/support", "fix the badge"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("tasks table missing %q:\n%s", want, stdout)
		}
	}
	compareGolden(t, "board_tasks.txt", stdout)
}

// TestBoardTasksPassesTheBoardDocumentThrough pins the wrap: --json emits the
// board's own {"tasks":[...],"cursor":"..."} document, byte for byte after
// re-indentation, with no second schema.
func TestBoardTasksPassesTheBoardDocumentThrough(t *testing.T) {
	document := json.RawMessage(`{"tasks":[],"cursor":"42"}`)
	reader := &fakeBoardReader{tasks: document}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "tasks", "--json")
	requireExit(t, code, ExitOK, stderr)
	var decoded struct {
		Tasks  []any  `json:"tasks"`
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("tasks --json: %v\n%s", err, stdout)
	}
	if decoded.Tasks == nil || decoded.Cursor != "42" {
		t.Fatalf("tasks document = %+v (cursor must survive)", decoded)
	}
	// An empty board is an empty list, not an error and not a null.
	if !strings.Contains(stdout, `"tasks": []`) {
		t.Fatalf("empty tasks document =\n%s", stdout)
	}
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "tasks")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, "no tasks") {
		t.Fatalf("human empty tasks = %q", stdout)
	}
}

// TestBoardTaskUnknownAndUnreadableAreTheBoards404 pins D.5's second state:
// `board task` never invents a 403. Both an unknown id and an unreadable
// channel arrive as the board's 404 message_not_found and stay that way.
func TestBoardTaskUnknownAndUnreadableAreTheBoards404(t *testing.T) {
	refusal := &Error{
		Code: "message_not_found", Message: "message not found: #999999",
	}
	reader := &fakeBoardReader{threadErr: refusal}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "task", "999999", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("an unknown task wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "message_not_found" {
		t.Fatalf("a board 404 was relabeled: %+v", envelope.Error)
	}
	if len(reader.threadReqs) != 1 || reader.threadReqs[0].Ref != "999999" {
		t.Fatalf("thread requests = %+v", reader.threadReqs)
	}
}

// TestBoardTaskThread pins the thread read and its human shape (root facts plus
// the reply rows).
func TestBoardTaskThread(t *testing.T) {
	document := json.RawMessage(`{
 "message":{"id":"21","channel":"acme","text":"root","createdAt":"2026-12-15T09:00:00Z",
  "by":{"handle":"local:user:alice","name":"Alice"},"task":{"state":"ready","owner":"local:user:alice"}},
 "replies":[{"id":"22","text":"reply","createdAt":"2026-12-15T09:01:00Z","by":{"handle":"local:user:bob","name":"Bob"}}],
 "cursor":"22"}`)
	reader := &fakeBoardReader{thread: document}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "task", "21", "--json")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, `"message"`) || !strings.Contains(stdout, `"replies"`) {
		t.Fatalf("thread --json =\n%s", stdout)
	}

	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "task", "21", "--limit", "10", "--after", "9")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"id", "21", "state", "ready", "replies", "local:user:bob"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human thread missing %q:\n%s", want, stdout)
		}
	}
	request := reader.threadReqs[1]
	if request.Ref != "21" || request.Limit != 10 || request.After != "9" {
		t.Fatalf("thread request = %+v", request)
	}
}

// TestBoardMessagesStates pins D.5's third vocabulary: the messages route is a
// list, so an unknown child under a readable ancestor is a 200 with an empty
// list (not an error), while no readable ancestor is the board's 404 not_found
// and a key refusal with a relation held is 403 forbidden. All three arrive as
// the board's own codes.
func TestBoardMessagesStates(t *testing.T) {
	registry := New(ReadOnlyCommands()...)

	// 200 with an empty list: an unknown child of a readable ancestor.
	reader := &fakeBoardReader{messages: json.RawMessage(`{"messages":[],"cursor":"17"}`)}
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "messages", "--channel", "acme/ghost", "--json")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, `"messages": []`) || !strings.Contains(stdout, `"cursor": "17"`) {
		t.Fatalf("unknown child document =\n%s", stdout)
	}

	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "messages", "--channel", "acme/ghost", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "" {
		t.Fatalf("empty --ids = %q", stdout)
	}
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(reader), "messages", "--channel", "acme/ghost")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, "no messages") {
		t.Fatalf("human empty messages = %q", stdout)
	}

	// No readable ancestor: 404 not_found.
	notFound := &fakeBoardReader{messagesErr: &Error{Code: "not_found", Message: "not found"}}
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(notFound), "messages", "--channel", "other/x", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("not_found wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "not_found" {
		t.Fatalf("the 404 was relabeled: %+v", envelope.Error)
	}

	// A key refusal with a relation held: 403 forbidden.
	forbidden := &fakeBoardReader{messagesErr: &Error{Code: "forbidden", Message: "permission denied: missing board.read"}}
	code, stdout, stderr = dispatchModule(t, registry, "board", boardEnv(forbidden), "messages", "--channel", "work", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("forbidden wrote stdout: %q", stdout)
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "forbidden" {
		t.Fatalf("the 403 was relabeled: %+v", envelope.Error)
	}
}

// TestBoardUsageErrors pins --channel required, the limit rule and the flag
// mistakes: every one exits 2 before a reader call.
func TestBoardUsageErrors(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	reader := &fakeBoardReader{}
	cases := [][]string{
		{"status", "extra"},
		{"channels", "--json", "--ids"},
		{"channels", "--limit", "0"},
		{"channels", "--limit", "abc"},
		{"tasks", "--json", "--ids"},
		{"tasks", "--limit", "-1"},
		{"tasks", "--label", ""},
		{"task"},
		{"task", "a", "b"},
		{"messages"},
		{"messages", "--channel", "   "},
	}
	for _, args := range cases {
		code, stdout, _ := dispatchModule(t, registry, "board", boardEnv(reader), args...)
		if code != ExitUsage {
			t.Fatalf("%v exit=%d, want 2", args, code)
		}
		if stdout != "" {
			t.Fatalf("%v wrote stdout: %q", args, stdout)
		}
	}
	if len(reader.channelReqs)+len(reader.taskReqs)+len(reader.threadReqs)+
		len(reader.messageReqs)+reader.discoveryGot+reader.meGot != 0 {
		t.Fatalf("usage errors reached the reader: %+v", reader)
	}

	// The unknown verb lists the registered board verbs.
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "bogus")
	if code != ExitUsage || stdout != "" {
		t.Fatalf("unknown board verb = %d stdout=%q stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "channels, messages, status, task, tasks") {
		t.Fatalf("unknown-verb message did not list the board table:\n%s", stderr)
	}
}

// TestBoardJSONFailureEnvelope pins the one-document rule for a board error with
// a hint: the board's own code/message/hint survive unchanged.
func TestBoardJSONFailureEnvelope(t *testing.T) {
	refusal := &Error{
		Code:    "invalid_after",
		Message: "after isn't a cursor on this board",
		Hint:    "use the cursor from the previous page",
	}
	reader := &fakeBoardReader{tasksErr: refusal}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatchModule(t, registry, "board", boardEnv(reader), "tasks", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("failure wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "invalid_after" || envelope.Error.Hint == "" {
		t.Fatalf("the board's hint did not survive: %+v", envelope.Error)
	}
}
