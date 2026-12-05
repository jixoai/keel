package browserport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/plugincontext"
)

type wireFixture struct {
	wire    *Wire
	mock    *Mock
	signer  *plugincontext.Signer
	secret  string
	audit   *MemoryAudit
	journal *Journal
}

func newWireFixture(t *testing.T, maxBody int64) wireFixture {
	t.Helper()
	return newWireFixtureWithPort(t, maxBody, NewMock(DefaultMockConfig()))
}

func newWireFixtureWithPort(t *testing.T, maxBody int64, port Port) wireFixture {
	t.Helper()
	return newWireFixtureWithStores(t, maxBody, port, newFakeJournalStore(), NewMemoryAudit())
}

func newWireFixtureWithStores(t *testing.T, maxBody int64, port Port, journalStore JournalStore, auditStore AuditStore) wireFixture {
	t.Helper()
	const wireSecret = "wire-secret-0123456789abcdef"
	registry := plugincontext.NewKeyRegistry([]string{"browser.use"})
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{
		Secret:   []byte("envelope-secret-0123456789abcdef"),
		Registry: registry,
		TTL:      30 * time.Second,
	})
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   []byte("envelope-secret-0123456789abcdef"),
		Registry: registry,
		Replay:   signer.Replay(),
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	auditor, err := NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal, err := NewJournal(journalStore, 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	journal.SetAuditor(auditor)
	wire, err := NewWire(WireOptions{Port: port, Secret: []byte(wireSecret), Verifier: verifier, Audience: plugincontext.Audience{PluginID: "lens", Tool: "browser"}, Audit: auditor, Journal: journal, Adapter: "test", MaxBody: maxBody})
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	fixture := wireFixture{wire: wire, signer: signer, secret: wireSecret, journal: journal}
	if memory, ok := auditStore.(*MemoryAudit); ok {
		fixture.audit = memory
	}
	if mock, ok := port.(*Mock); ok {
		fixture.mock = mock
	}
	return fixture
}

func (f wireFixture) envelope(t *testing.T) json.RawMessage {
	t.Helper()
	envelope, err := f.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID:    "tenant-a",
		BotID:       "bot-1",
		AccountID:   "account-1",
		SessionID:   "session-1",
		ToolCallID:  "tool-call-1",
		Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: "lens", Tool: "browser"})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := json.Marshal(map[string]json.RawMessage{plugincontext.EnvelopeKey: mustJSON(t, envelope)})
	if err != nil {
		t.Fatalf("marshal invocation: %v", err)
	}
	return raw
}

func (f wireFixture) envelopeForTool(t *testing.T, tool string, botID string) json.RawMessage {
	t.Helper()
	envelope, err := f.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID:    "tenant-a",
		BotID:       botID,
		AccountID:   "account-1",
		SessionID:   "session-1",
		ToolCallID:  "tool-call-1",
		Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: "lens", Tool: tool})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := json.Marshal(map[string]json.RawMessage{plugincontext.EnvelopeKey: mustJSON(t, envelope)})
	if err != nil {
		t.Fatalf("marshal invocation: %v", err)
	}
	return raw
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

type wireCall struct {
	V          int             `json:"v"`
	RequestID  string          `json:"requestId"`
	Command    string          `json:"command"`
	LeaseID    string          `json:"leaseId"`
	AccountRef string          `json:"accountRef"`
	ProfileRef string          `json:"profileRef"`
	DeadlineMs int             `json:"deadlineMs"`
	Invocation json.RawMessage `json:"invocation"`
	Args       map[string]any  `json:"args"`
}

func (f wireFixture) call(t *testing.T, call wireCall, auth string) *httptest.ResponseRecorder {
	t.Helper()
	return f.callWithContext(t, call, auth, context.Background())
}

func (f wireFixture) callWithContext(t *testing.T, call wireCall, auth string, ctx context.Context) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, WirePath, bytes.NewReader(raw)).WithContext(ctx)
	req.Host = "127.0.0.1:54321"
	req.RemoteAddr = "127.0.0.1:54321"
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	recorder := httptest.NewRecorder()
	f.wire.ServeHTTP(recorder, req)
	return recorder
}

func (f wireFixture) baseCall(t *testing.T, command Command) wireCall {
	t.Helper()
	return wireCall{
		V:          1,
		RequestID:  "req-" + string(command),
		Command:    string(command),
		AccountRef: "acct-alpha",
		ProfileRef: "profile-alpha",
		DeadlineMs: 30000,
		Invocation: f.envelope(t),
		Args:       map[string]any{},
	}
}

func decodeWireResult(t *testing.T, recorder *httptest.ResponseRecorder) wireResponse {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var result wireResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return result
}

func decodeWireFailure(t *testing.T, recorder *httptest.ResponseRecorder) wireFailure {
	t.Helper()
	var failure wireFailure
	if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode failure: %v", err)
	}
	return failure
}

func TestWireRequiresSecretAndEnvelope(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"

	if recorder := fixture.call(t, call, ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("missing secret: status %d", recorder.Code)
	}
	if recorder := fixture.call(t, call, "wrong-secret-wrong-secret!"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: status %d", recorder.Code)
	}
	call.Invocation = nil
	if recorder := fixture.call(t, call, fixture.secret); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("missing envelope: status %d", recorder.Code)
	}
	// A tampered signature is a foreign token, not a malformed request.
	call = fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(call.Invocation, &wrapper); err != nil {
		t.Fatal(err)
	}
	var envelope plugincontext.Envelope
	if err := json.Unmarshal(wrapper[plugincontext.EnvelopeKey], &envelope); err != nil {
		t.Fatal(err)
	}
	envelope.AccountID = "account-2"
	wrapper[plugincontext.EnvelopeKey] = mustJSON(t, envelope)
	call.Invocation = mustJSON(t, wrapper)
	if recorder := fixture.call(t, call, fixture.secret); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("tampered envelope: status %d", recorder.Code)
	}
}

func TestWireOpenReadHeartbeat(t *testing.T) {
	fixture := newWireFixture(t, 0)
	open := fixture.baseCall(t, CommandOpen)
	open.Args["url"] = "https://mock.example/dashboard"
	opened := decodeWireResult(t, fixture.call(t, open, fixture.secret))
	if opened.Outcome != OutcomeOK || opened.LeaseID == "" || opened.Lease == nil {
		t.Fatalf("open result: %+v", opened.Result)
	}

	read := fixture.baseCall(t, CommandRead)
	read.LeaseID = opened.LeaseID
	read.Args["format"] = "text"
	readResult := decodeWireResult(t, fixture.call(t, read, fixture.secret))
	if readResult.Outcome != OutcomeOK || !strings.Contains(readResult.Evidence.Text, "Dashboard") {
		t.Fatalf("read result: %+v", readResult.Result)
	}

	heartbeat := fixture.baseCall(t, wireHeartbeat)
	heartbeat.Command = string(wireHeartbeat)
	heartbeat.LeaseID = opened.LeaseID
	beat := decodeWireResult(t, fixture.call(t, heartbeat, fixture.secret))
	if beat.Outcome != OutcomeOK || beat.Lease == nil || beat.Lease.LeaseID != opened.LeaseID {
		t.Fatalf("heartbeat result: %+v", beat.Result)
	}
}

func TestWireValidatesRequest(t *testing.T) {
	fixture := newWireFixture(t, 0)
	tests := []struct {
		name   string
		change func(*wireCall)
		status int
		code   ErrorCode
	}{
		{"version", func(call *wireCall) { call.V = 2 }, http.StatusBadRequest, CodeInvalidRequest},
		{"unknown command", func(call *wireCall) { call.Command = "navigate" }, http.StatusBadRequest, CodeUnsupported},
		{"missing lease", func(call *wireCall) { call.Command = string(CommandRead) }, http.StatusBadRequest, CodeInvalidRequest},
		{"open without url", func(call *wireCall) { delete(call.Args, "url") }, http.StatusBadRequest, CodeInvalidRequest},
		{"bad ref", func(call *wireCall) { call.AccountRef = "two words" }, http.StatusForbidden, CodePolicyDenied},
		{"deadline", func(call *wireCall) { call.DeadlineMs = 10 }, http.StatusBadRequest, CodeInvalidRequest},
		{"identity in args", func(call *wireCall) { call.Args["tenantId"] = "tenant-b" }, http.StatusBadRequest, CodeInvalidRequest},
		{"empty waitFor", func(call *wireCall) { call.Command = string(CommandWaitFor) }, http.StatusBadRequest, CodeInvalidRequest},
		{"heartbeat without lease", func(call *wireCall) { call.Command = string(wireHeartbeat) }, http.StatusBadRequest, CodeInvalidRequest},
		{"open with lease", func(call *wireCall) { call.LeaseID = "lease-1" }, http.StatusBadRequest, CodeInvalidRequest},
		{"read rejects ref", func(call *wireCall) {
			call.Command, call.LeaseID = string(CommandRead), "lease-1"
			call.Args = map[string]any{"ref": "#home"}
		}, http.StatusBadRequest, CodeInvalidRequest},
		{"fill rejects ref", func(call *wireCall) {
			call.Command, call.LeaseID = string(CommandFill), "lease-1"
			call.Args = map[string]any{"ref": "#email", "value": "x@example.test"}
		}, http.StatusBadRequest, CodeInvalidRequest},
		{"press rejects ref", func(call *wireCall) {
			call.Command, call.LeaseID = string(CommandPress), "lease-1"
			call.Args = map[string]any{"ref": "#submit", "key": "Enter"}
		}, http.StatusBadRequest, CodeInvalidRequest},
		{"upload rejects ref", func(call *wireCall) {
			call.Command, call.LeaseID = string(CommandUpload), "lease-1"
			call.Args = map[string]any{"ref": "#export", "fileRef": "file-1"}
		}, http.StatusBadRequest, CodeInvalidRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			call := fixture.baseCall(t, CommandOpen)
			call.Args["url"] = "https://mock.example/dashboard"
			test.change(&call)
			recorder := fixture.call(t, call, fixture.secret)
			if recorder.Code != test.status {
				t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
			}
			if failure := decodeWireFailure(t, recorder); failure.Error == nil || failure.Error.Code != test.code {
				t.Fatalf("failure: %+v", failure)
			}
		})
	}
}

func TestWireRequiresTheBrowserAudience(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	call.Invocation = fixture.envelopeForTool(t, "other-tool", "bot-1")
	if recorder := fixture.call(t, call, fixture.secret); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("foreign audience: status %d", recorder.Code)
	}
}

func TestWireRequiresBotIdentity(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	call.Invocation = fixture.envelopeForTool(t, "browser", "")
	if recorder := fixture.call(t, call, fixture.secret); recorder.Code != http.StatusForbidden {
		t.Fatalf("missing bot: status %d", recorder.Code)
	}
}

func TestWireInvalidShapeDoesNotBurnTheEnvelope(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	bad := call
	bad.Args = map[string]any{}
	if recorder := fixture.call(t, bad, fixture.secret); recorder.Code != http.StatusBadRequest {
		t.Fatalf("bad open: status %d", recorder.Code)
	}
	call.Args["url"] = "https://mock.example/dashboard"
	if recorder := fixture.call(t, call, fixture.secret); recorder.Code != http.StatusOK {
		t.Fatalf("retry with same envelope: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestWireRejectsArgsOutsideTheCommandRow(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	call.Args["selector"] = "#submit"
	recorder := fixture.call(t, call, fixture.secret)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d", recorder.Code)
	}
	if failure := decodeWireFailure(t, recorder); failure.Error == nil || failure.Error.Code != CodeInvalidRequest {
		t.Fatalf("failure: %+v", failure)
	}
}

func TestWireRejectsOversizeBody(t *testing.T) {
	fixture := newWireFixture(t, 64)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	recorder := fixture.call(t, call, fixture.secret)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", recorder.Code)
	}
}

func TestWireConsumesEnvelopeNonce(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	decodeWireResult(t, fixture.call(t, call, fixture.secret))
	recorder := fixture.call(t, call, fixture.secret)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("replayed envelope: status %d", recorder.Code)
	}
}

func TestWireRequiresLoopbackHostAndPeer(t *testing.T) {
	fixture := newWireFixture(t, 0)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	send := func(host, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, WirePath, bytes.NewReader(raw))
		req.Host = host
		req.RemoteAddr = remote
		req.Header.Set("Authorization", "Bearer "+fixture.secret)
		recorder := httptest.NewRecorder()
		fixture.wire.ServeHTTP(recorder, req)
		return recorder
	}
	// A DNS-rebinding Host is refused even when the peer is loopback.
	if recorder := send("evil.example", "127.0.0.1:54321"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// A non-loopback transport peer is refused even with a loopback Host.
	if recorder := send("127.0.0.1:54321", "198.51.100.7:4444"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
}
