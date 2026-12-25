package toolsurface

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

func mustRaw(t *testing.T, document any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return encoded
}

// TestBrowserToolSurfaceClosedContract pins S3.1: product extra name, builtin
// set unchanged, advertised enum exactly 15 actions (no heartbeat), sequential
// mode, unknown_action with availableActions and no backend call, and a nil
// backend answering not_wired.
func TestBrowserToolSurfaceClosedContract(t *testing.T) {
	if names := BuiltinNames(); len(names) != 11 {
		t.Fatalf("builtin surface = %d tools, want 11 (browser is a product extra)", len(names))
	}
	for _, name := range BuiltinNames() {
		if name == Browser {
			t.Fatal("browser must not be a builtin tool name")
		}
	}
	if got := len(BrowserActions()); got != 15 {
		t.Fatalf("BrowserActions = %d, want 15", got)
	}
	wantActions := []string{
		"open", "read", "snapshot", "click", "fill", "press", "scroll",
		"waitFor", "upload", "download", "screenshot", "getState",
		"resume", "release", "close",
	}
	if !reflect.DeepEqual(BrowserActions(), wantActions) {
		t.Fatalf("BrowserActions = %v, want %v", BrowserActions(), wantActions)
	}
	for _, action := range BrowserActions() {
		if action == "heartbeat" {
			t.Fatal("heartbeat must not be a model action")
		}
	}

	backend := &browserBackendFake{}
	tool := NewBrowserTool(backend)
	if tool.Name() != Browser {
		t.Fatalf("tool name = %q, want %q", tool.Name(), Browser)
	}
	if tool.ExecutionMode() != agentcore.ToolExecutionSequential {
		t.Fatalf("execution mode = %q, want sequential", tool.ExecutionMode())
	}
	// Advertised schema carries the closed enum.
	var schema struct {
		Properties struct {
			Action struct {
				Enum []string `json:"enum"`
			} `json:"action"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Schema(), &schema); err != nil {
		t.Fatalf("tool schema: %v", err)
	}
	if !reflect.DeepEqual(schema.Properties.Action.Enum, wantActions) {
		t.Fatalf("advertised action enum = %v, want %v", schema.Properties.Action.Enum, wantActions)
	}
	if !reflect.DeepEqual(schema.Required, []string{"action"}) {
		t.Fatalf("schema required = %v, want [action]", schema.Required)
	}
	// The advertised schema never names identity/ref/requestId/authMethod keys.
	var generic map[string]any
	if err := json.Unmarshal(tool.Schema(), &generic); err != nil {
		t.Fatal(err)
	}
	props, _ := generic["properties"].(map[string]any)
	for _, forbidden := range []string{"accountRef", "profileRef", "tenantId", "botId", "accountId", "sessionId", "toolCallId", "pluginId", "requestId", "authMethod"} {
		if _, found := props[forbidden]; found {
			t.Fatalf("advertised schema exposes forbidden field %q", forbidden)
		}
	}
	// Description states the closed set, trusted identity and human/unknown rules.
	for _, phrase := range []string{
		"closed", "open, read, snapshot, click, fill, press, scroll, waitFor, upload, download, screenshot, getState, resume, release, close",
		"trusted", "needs_human", "resume", "unknown_outcome", "NOT an error", "do not type credentials",
	} {
		if !strings.Contains(browserToolDescription, phrase) {
			t.Fatalf("browser description omits %q", phrase)
		}
	}

	// Validation schema keeps action a plain string (out-of-set reaches typed
	// unknown_action, not generic validation).
	validator, ok := tool.(interface{ ValidationSchema() json.RawMessage })
	if !ok {
		t.Fatal("browser tool does not implement ArgumentValidator")
	}
	var validation struct {
		Properties struct {
			Action struct {
				Type string   `json:"type"`
				Enum []string `json:"enum"`
			} `json:"action"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(validator.ValidationSchema(), &validation); err != nil {
		t.Fatalf("validation schema: %v", err)
	}
	if validation.Properties.Action.Type != "string" || len(validation.Properties.Action.Enum) != 0 {
		t.Fatalf("validation schema action = %+v, want plain string without enum", validation.Properties.Action)
	}

	// Unknown action returns typed unknown_action with availableActions and
	// never calls the backend. heartbeat is refused the same way.
	for _, unknown := range []string{"deleteEverything", "heartbeat"} {
		result, err := tool.Execute(context.Background(), "call-unknown", json.RawMessage(`{"action":"`+unknown+`"}`), nil)
		if err != nil {
			t.Fatalf("%s err = %v", unknown, err)
		}
		problem := toolErrorDocument(t, result)
		if problem["code"] != CodeUnknownAction {
			t.Fatalf("%s code = %v, want %s", unknown, problem["code"], CodeUnknownAction)
		}
		available, ok := problem["availableActions"].([]string)
		if !ok || !reflect.DeepEqual(available, wantActions) {
			t.Fatalf("%s availableActions = %#v, want the 15 closed actions", unknown, problem["availableActions"])
		}
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("%s was not an error result", unknown)
		}
		if backend.action != "" {
			t.Fatalf("%s reached the backend as %q", unknown, backend.action)
		}
	}

	// A known action delegates with the action and validated raw args.
	result, err := tool.Execute(context.Background(), "call-open", json.RawMessage(`{"action":"open","url":"https://example.test/"}`), nil)
	if err != nil {
		t.Fatalf("open err = %v", err)
	}
	if backend.action != BrowserActionOpen {
		t.Fatalf("backend action = %q, want open", backend.action)
	}
	if result.IsError != nil {
		t.Fatalf("open result is an error: %+v", result)
	}

	// Nil backend answers not_wired and never opens a profile.
	unwired := NewBrowserTool(nil)
	result, err = unwired.Execute(context.Background(), "call-open", json.RawMessage(`{"action":"open","url":"https://example.test/"}`), nil)
	if err != nil {
		t.Fatalf("nil backend err = %v", err)
	}
	problem := toolErrorDocument(t, result)
	if problem["code"] != CodeNotWired {
		t.Fatalf("nil backend code = %v, want %s", problem["code"], CodeNotWired)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("nil backend was not an error result")
	}
}

type browserBackendFake struct {
	action string
	args   json.RawMessage
}

func (f *browserBackendFake) Invoke(_ context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error) {
	f.action = action
	f.args = append(json.RawMessage(nil), args...)
	return agentcore.AgentToolResult{StructuredContent: map[string]any{"ok": true}}, nil
}

// TestBrowserArgsClosedMatrix pins S2.3/S3.1: per-command fields mirror the
// BrowserPort args matrix plus leaseId; identity/ref/authMethod/requestId keys
// and out-of-matrix fields are refused before dispatch; upload has no ref;
// bounds enforced; fileRef rejects host-path shapes.
func TestBrowserArgsClosedMatrix(t *testing.T) {
	valid := []struct {
		action string
		args   string
	}{
		{BrowserActionOpen, `{"action":"open","url":"https://example.test/"}`},
		{BrowserActionOpen, `{"action":"open","url":"https://example.test/path?q=1","timeoutMs":30000}`},
		{BrowserActionRead, `{"action":"read","leaseId":"lease-1"}`},
		{BrowserActionRead, `{"action":"read","leaseId":"lease-1","selector":"#main","format":"html","timeoutMs":1000}`},
		{BrowserActionSnapshot, `{"action":"snapshot","leaseId":"lease-1"}`},
		{BrowserActionClick, `{"action":"click","leaseId":"lease-1","selector":"#go"}`},
		{BrowserActionClick, `{"action":"click","leaseId":"lease-1","ref":"snap-1"}`},
		{BrowserActionFill, `{"action":"fill","leaseId":"lease-1","selector":"#email","value":"user@example.test"}`},
		{BrowserActionPress, `{"action":"press","leaseId":"lease-1","key":"Enter"}`},
		{BrowserActionPress, `{"action":"press","leaseId":"lease-1","selector":"#email","key":"Enter"}`},
		{BrowserActionScroll, `{"action":"scroll","leaseId":"lease-1","dx":0,"dy":-150}`},
		{BrowserActionWaitFor, `{"action":"waitFor","leaseId":"lease-1","text":"Ready"}`},
		{BrowserActionWaitFor, `{"action":"waitFor","leaseId":"lease-1","url":"/done"}`},
		{BrowserActionWaitFor, `{"action":"waitFor","leaseId":"lease-1","selector":"#done"}`},
		{BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"keel-file:abc123"}`},
		{BrowserActionDownload, `{"action":"download","leaseId":"lease-1","selector":"#export"}`},
		{BrowserActionDownload, `{"action":"download","leaseId":"lease-1","ref":"snap-1"}`},
		{BrowserActionScreenshot, `{"action":"screenshot","leaseId":"lease-1","fullPage":true}`},
		{BrowserActionGetState, `{"action":"getState","leaseId":"lease-1"}`},
		{BrowserActionResume, `{"action":"resume","leaseId":"lease-1"}`},
		{BrowserActionRelease, `{"action":"release","leaseId":"lease-1"}`},
		{BrowserActionClose, `{"action":"close","leaseId":"lease-1","timeoutMs":300000}`},
	}
	for _, testCase := range valid {
		if _, err := ParseBrowserArgs(testCase.action, json.RawMessage(testCase.args)); err != nil {
			t.Fatalf("valid %s %s rejected: %v", testCase.action, testCase.args, err)
		}
	}

	refused := []struct {
		name   string
		action string
		args   string
		field  string
	}{
		// Identity and ref keys are refused even when they look valid/matching.
		{"accountRef", BrowserActionOpen, `{"action":"open","url":"https://example.test/","accountRef":"keel-account:account-1"}`, "accountRef"},
		{"profileRef", BrowserActionOpen, `{"action":"open","url":"https://example.test/","profileRef":"keel-profile:account-1:default"}`, "profileRef"},
		{"tenantId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","tenantId":"tenant-a"}`, "tenantId"},
		{"botId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","botId":"bot-1"}`, "botId"},
		{"accountId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","accountId":"account-1"}`, "accountId"},
		{"sessionId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","sessionId":"session-1"}`, "sessionId"},
		{"toolCallId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","toolCallId":"call-1"}`, "toolCallId"},
		{"pluginId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","pluginId":"p"}`, "pluginId"},
		{"requestId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","requestId":"req-1"}`, "requestId"},
		{"authMethod", BrowserActionOpen, `{"action":"open","url":"https://example.test/","authMethod":"password"}`, "authMethod"},
		{"read url out of matrix", BrowserActionRead, `{"action":"read","leaseId":"lease-1","url":"https://example.test/"}`, "url"},
		{"upload ref", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"keel-file:abc","ref":"snap-1"}`, "ref"},
		{"open leaseId", BrowserActionOpen, `{"action":"open","url":"https://example.test/","leaseId":"lease-1"}`, "leaseId"},
		{"click missing lease", BrowserActionClick, `{"action":"click","selector":"#go"}`, "leaseId"},
		{"click missing selector/ref", BrowserActionClick, `{"action":"click","leaseId":"lease-1"}`, "selector"},
		{"fill missing selector", BrowserActionFill, `{"action":"fill","leaseId":"lease-1","value":"x"}`, "selector"},
		{"fill missing value", BrowserActionFill, `{"action":"fill","leaseId":"lease-1","selector":"#e"}`, "value"},
		{"press missing key", BrowserActionPress, `{"action":"press","leaseId":"lease-1"}`, "key"},
		{"waitFor empty", BrowserActionWaitFor, `{"action":"waitFor","leaseId":"lease-1"}`, "selector"},
		{"upload missing fileRef", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file"}`, "fileRef"},
		{"open relative url", BrowserActionOpen, `{"action":"open","url":"/relative"}`, "url"},
		{"open non-http url", BrowserActionOpen, `{"action":"open","url":"file:///etc/passwd"}`, "url"},
		{"upload host path", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"/etc/passwd"}`, "fileRef"},
		{"upload windows path", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"C:\\secret.txt"}`, "fileRef"},
		{"upload UNC path", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"\\\\server\\share"}`, "fileRef"},
		{"upload file scheme", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"file:secret"}`, "fileRef"},
		{"upload dotdot", BrowserActionUpload, `{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"a..b"}`, "fileRef"},
		{"read bad format", BrowserActionRead, `{"action":"read","leaseId":"lease-1","format":"markdown"}`, "format"},
		{"timeout below min", BrowserActionOpen, `{"action":"open","url":"https://example.test/","timeoutMs":999}`, "timeoutMs"},
		{"timeout above max", BrowserActionOpen, `{"action":"open","url":"https://example.test/","timeoutMs":300001}`, "timeoutMs"},
		{"timeout negative", BrowserActionOpen, `{"action":"open","url":"https://example.test/","timeoutMs":-1}`, "timeoutMs"},
		{"scroll dx out of bounds", BrowserActionScroll, `{"action":"scroll","leaseId":"lease-1","dx":100001}`, "dx"},
		{"scroll dy out of bounds", BrowserActionScroll, `{"action":"scroll","leaseId":"lease-1","dy":-100001}`, "dy"},
		{"url too long", BrowserActionOpen, `{"action":"open","url":"https://example.test/` + strings.Repeat("a", MaxBrowserURLBytes) + `"}`, "url"},
		{"selector too long", BrowserActionRead, `{"action":"read","leaseId":"lease-1","selector":"#` + strings.Repeat("a", MaxBrowserSelectorBytes) + `"}`, "selector"},
		{"value too long", BrowserActionFill, `{"action":"fill","leaseId":"lease-1","selector":"#e","value":"` + strings.Repeat("a", MaxBrowserValueBytes+1) + `"}`, "value"},
		{"key too long", BrowserActionPress, `{"action":"press","leaseId":"lease-1","key":"` + strings.Repeat("a", MaxBrowserKeyBytes+1) + `"}`, "key"},
		{"text too long", BrowserActionWaitFor, `{"action":"waitFor","leaseId":"lease-1","text":"` + strings.Repeat("a", MaxBrowserTextBytes+1) + `"}`, "text"},
		{"leaseId too long", BrowserActionRead, `{"action":"read","leaseId":"` + strings.Repeat("a", MaxBrowserLeaseIDBytes+1) + `"}`, "leaseId"},
		{"selector whitespace", BrowserActionRead, `{"action":"read","leaseId":"lease-1","selector":"#a #b"}`, "selector"},
		{"leaseId whitespace", BrowserActionRead, `{"action":"read","leaseId":"lease 1"}`, "leaseId"},
		{"wrong type", BrowserActionOpen, `{"action":"open","url":123}`, "url"},
		{"fullPage wrong type", BrowserActionScreenshot, `{"action":"screenshot","leaseId":"lease-1","fullPage":"yes"}`, "fullPage"},
		{"action mismatch", BrowserActionOpen, `{"action":"read","url":"https://example.test/"}`, "action"},
	}
	for _, testCase := range refused {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := ParseBrowserArgs(testCase.action, json.RawMessage(testCase.args))
			if err == nil {
				t.Fatalf("%s %s accepted, want refusal", testCase.action, testCase.args)
			}
			argsErr, ok := err.(*BrowserArgsError)
			if !ok {
				t.Fatalf("error = %T %v, want *BrowserArgsError", err, err)
			}
			if testCase.field != "" && argsErr.Field != testCase.field {
				t.Fatalf("field = %q, want %q (message %q)", argsErr.Field, testCase.field, argsErr.Message)
			}
		})
	}
	// Non-object arguments are refused.
	for _, raw := range []string{``, `null`, `[]`, `"x"`, `{"action":`, `{}`} {
		if _, err := ParseBrowserArgs(BrowserActionOpen, json.RawMessage(raw)); err == nil {
			t.Fatalf("raw %q accepted for open", raw)
		}
	}
	if _, err := ParseBrowserArgs("heartbeat", json.RawMessage(`{"action":"heartbeat"}`)); err == nil {
		t.Fatal("heartbeat accepted as a browser action")
	}
}

// TestBrowserArgsParsesTypedFields pins the typed mapping produced by
// ParseBrowserArgs for the fields the product backend forwards to BrowserPort.
func TestBrowserArgsParsesTypedFields(t *testing.T) {
	args, err := ParseBrowserArgs(BrowserActionScroll, json.RawMessage(`{"action":"scroll","leaseId":"lease-1","dx":10,"dy":-20,"timeoutMs":5000}`))
	if err != nil {
		t.Fatalf("scroll: %v", err)
	}
	if args.LeaseID != "lease-1" || args.DX != 10 || args.DY != -20 || args.TimeoutMs != 5000 {
		t.Fatalf("scroll args = %+v", args)
	}
	args, err = ParseBrowserArgs(BrowserActionScreenshot, json.RawMessage(`{"action":"screenshot","leaseId":"lease-1","fullPage":true}`))
	if err != nil || !args.FullPage {
		t.Fatalf("screenshot args = %+v err=%v", args, err)
	}
	args, err = ParseBrowserArgs(BrowserActionRead, json.RawMessage(`{"action":"read","leaseId":"lease-1","format":"html"}`))
	if err != nil || args.Format != "html" {
		t.Fatalf("read args = %+v err=%v", args, err)
	}
	args, err = ParseBrowserArgs(BrowserActionFill, json.RawMessage(`{"action":"fill","leaseId":"lease-1","selector":"#email","value":"abc"}`))
	if err != nil || args.Selector != "#email" || args.Value != "abc" {
		t.Fatalf("fill args = %+v err=%v", args, err)
	}
	args, err = ParseBrowserArgs(BrowserActionUpload, json.RawMessage(`{"action":"upload","leaseId":"lease-1","selector":"#file","fileRef":"keel-file:abc"}`))
	if err != nil || args.FileRef != "keel-file:abc" {
		t.Fatalf("upload args = %+v err=%v", args, err)
	}
}

// TestBrowserToolDescriptionAndActionsAreExact guards against the description
// and action list drifting from the contract.
func TestBrowserToolDescriptionAndActionsAreExact(t *testing.T) {
	if got := BrowserActions(); len(got) != 15 {
		t.Fatalf("actions = %v", got)
	}
	if !strings.Contains(browserToolDescription, "heartbeat is not a model action") {
		t.Fatal("description does not state heartbeat is not a model action")
	}
}
