package browserport

// Wire-level tests for the caller journal HTTP read route (change
// keel-browser-port, design §1/§5). The route shares the command wire's
// loopback check, per-process bearer secret and host-signed keel.invocation
// envelope; a row is released only when the verified five-field binding matches
// the stored row. Every read is audited (identifiers and opaque refs only), and an audit
// failure withholds the row.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/plugincontext"
)

type journalHTTPFixture struct {
	wire    *Wire
	signer  *plugincontext.Signer
	secret  string
	journal *Journal
	store   *fakeJournalStore
	audit   *MemoryAudit
}

func newJournalHTTPFixture(t *testing.T, withJournal bool) journalHTTPFixture {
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
	auditor, err := NewAuditor(NewMemoryAudit())
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	store := newFakeJournalStore()
	var journal *Journal
	if withJournal {
		journal, err = NewJournal(store, 0)
		if err != nil {
			t.Fatalf("journal: %v", err)
		}
		journal.SetAuditor(auditor)
	}
	wire, err := NewWire(WireOptions{
		Port:     NewMock(DefaultMockConfig()),
		Secret:   []byte(wireSecret),
		Verifier: verifier,
		Audience: plugincontext.Audience{PluginID: "lens", Tool: "browser"},
		Audit:    auditor,
		Journal:  journal,
		Adapter:  "test",
	})
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	memory, _ := auditor.store.(*MemoryAudit)
	return journalHTTPFixture{wire: wire, signer: signer, secret: wireSecret, journal: journal, store: store, audit: memory}
}

func (f journalHTTPFixture) envelopeHeader(t *testing.T) string {
	t.Helper()
	return f.envelopeForToolCall(t, "tool-call-1")
}

func (f journalHTTPFixture) envelopeForToolCall(t *testing.T, toolCallID string) string {
	t.Helper()
	envelope, err := f.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
		SessionID: "session-1", ToolCallID: toolCallID,
		Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: "lens", Tool: "browser"})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := plugincontext.MarshalEnvelope(envelope)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return string(raw)
}

func (f journalHTTPFixture) postCommand(t *testing.T, requestID string, command Command, leaseID, rawEnvelope string, args map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	wrapper, err := json.Marshal(map[string]json.RawMessage{
		plugincontext.EnvelopeKey: json.RawMessage(rawEnvelope),
	})
	if err != nil {
		t.Fatalf("wrapper: %v", err)
	}
	body, err := json.Marshal(struct {
		V          int             `json:"v"`
		RequestID  string          `json:"requestId"`
		Command    string          `json:"command"`
		LeaseID    string          `json:"leaseId"`
		AccountRef string          `json:"accountRef"`
		ProfileRef string          `json:"profileRef"`
		DeadlineMs int             `json:"deadlineMs"`
		Invocation json.RawMessage `json:"invocation"`
		Args       map[string]any  `json:"args"`
	}{
		V: 1, RequestID: requestID, Command: string(command), LeaseID: leaseID,
		AccountRef: "acct-alpha", ProfileRef: "profile-alpha", DeadlineMs: 30000,
		Invocation: wrapper, Args: args,
	})
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, WirePath, strings.NewReader(string(body)))
	req.Host = "127.0.0.1:13750"
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer "+f.secret)
	recorder := httptest.NewRecorder()
	f.wire.ServeHTTP(recorder, req)
	return recorder
}

func (f journalHTTPFixture) recordEntry(t *testing.T) JournalEntry {
	t.Helper()
	invocation := Invocation{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
		SessionID: "session-1", ToolCallID: "tool-call-1", PluginID: "lens",
	}
	request := Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandClick, LeaseID: "lease-1", Args: Args{Selector: "#submit"},
	}
	entry, err := f.journal.RecordUnknown(context.Background(), invocation, "req-1", request, Result{
		Outcome: OutcomeUnknownOutcome, Attempted: true,
		Evidence: Evidence{
			HTML:       `<html><body>secret page body hunter2</body></html>`,
			Text:       "secret page text Authorization: Bearer tok-live",
			HTMLRef:    "blob:sha256:deadbeef",
			HTMLSha256: strings.Repeat("a", 64),
		},
	})
	if err != nil {
		t.Fatalf("record unknown: %v", err)
	}
	return entry
}

func (f journalHTTPFixture) do(t *testing.T, method, path, secret, invocation, meatHost, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Host = "127.0.0.1:13750"
	req.RemoteAddr = "127.0.0.1:54321"
	if meatHost != "" {
		req.Host = meatHost
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if invocation != "" {
		req.Header.Set(WireInvocationHeader, invocation)
	}
	recorder := httptest.NewRecorder()
	f.wire.ServeJournalHTTP(recorder, req)
	return recorder
}

func TestJournalHTTPCallerReadsOwnRow(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+entry.JournalID, fixture.secret, fixture.envelopeHeader(t), "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response journalHTTPResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v (%s)", err, recorder.Body.String())
	}
	if response.V != WireVersion || response.Journal.JournalID != entry.JournalID ||
		response.Journal.TenantID != "tenant-a" || response.Journal.BotID != "bot-1" ||
		response.Journal.ToolCallID != "tool-call-1" ||
		response.Journal.AccountRef != "acct-alpha" || response.Journal.ProfileRef != "profile-alpha" ||
		response.Journal.HTMLSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("journal response = %+v", response)
	}
	// The response carries identifiers, the opaque accountRef/profileRef and
	// evidence hashes only: no page body, form value, blob ref or credential.
	body := recorder.Body.String()
	for _, forbidden := range []string{"secret page", "hunter2", "blob:", "tok-live", "Bearer", "<html>"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("journal HTTP response leaked %q: %s", forbidden, body)
		}
	}
}

func TestJournalHTTPRequiresSecretAndEnvelope(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	path := WireJournalPrefix + entry.JournalID

	// No secret, wrong secret, session token and bot key are all refused before
	// the journal is read.
	for _, secret := range []string{"", "wrong-secret-wrong-secret", "keel_sess_abcdef", "keel_bot_abcdef"} {
		recorder := fixture.do(t, http.MethodGet, path, secret, fixture.envelopeHeader(t), "", "")
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("secret %q: status %d: %s", secret, recorder.Code, recorder.Body.String())
		}
		var failure wireFailure
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
			t.Fatalf("decode failure: %v", err)
		}
		if failure.Error == nil || failure.Error.Code != CodePolicyDenied {
			t.Fatalf("secret %q failure = %+v", secret, failure)
		}
	}
	// Missing, malformed and foreign-audience envelopes are refused.
	valid := fixture.envelopeHeader(t)
	for name, invocation := range map[string]string{
		"missing":   "",
		"malformed": `{"not":"an-envelope"}`,
		"empty":     "{}",
	} {
		recorder := fixture.do(t, http.MethodGet, path, fixture.secret, invocation, "", "")
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s envelope: status %d: %s", name, recorder.Code, recorder.Body.String())
		}
	}
	// A wrong secret must not consume anything: reusing the same envelope with
	// the real secret still succeeds.
	if recorder := fixture.do(t, http.MethodGet, path, fixture.secret, valid, "", ""); recorder.Code != http.StatusOK {
		t.Fatalf("read with the real secret: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// The journal read is idempotent on its authority factors: it verifies the
	// envelope read-only without consuming the nonce, so the sidecar can read a
	// journalId produced by its command POST with the same trusted tool-call
	// envelope (TestJournalHTTPCommandThenJournalReadSameEnvelope proves that
	// exact order).
	if recorder := fixture.do(t, http.MethodGet, path, fixture.secret, valid, "", ""); recorder.Code != http.StatusOK {
		t.Fatalf("repeated read with the same envelope: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestJournalHTTPMismatchedBindingFailsClosed(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	path := WireJournalPrefix + entry.JournalID

	sign := func(tenant, bot, account, session, toolCall string) string {
		envelope, err := fixture.signer.Sign(context.Background(), plugincontext.Principal{
			TenantID: tenant, BotID: bot, AccountID: account,
			SessionID: session, ToolCallID: toolCall,
			Permissions: []string{"browser.use"},
		}, plugincontext.Audience{PluginID: "lens", Tool: "browser"})
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		raw, err := plugincontext.MarshalEnvelope(envelope)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(raw)
	}

	cases := []struct {
		name                              string
		tenant, bot, account, session, tc string
	}{
		{"foreign tenant", "tenant-b", "bot-1", "account-1", "session-1", "tool-call-1"},
		{"foreign bot", "tenant-a", "bot-2", "account-1", "session-1", "tool-call-1"},
		{"foreign account", "tenant-a", "bot-1", "account-2", "session-1", "tool-call-1"},
		{"foreign session", "tenant-a", "bot-1", "account-1", "session-2", "tool-call-1"},
		{"foreign tool call", "tenant-a", "bot-1", "account-1", "session-1", "tool-call-2"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := fixture.do(t, http.MethodGet, path, fixture.secret,
				sign(testCase.tenant, testCase.bot, testCase.account, testCase.session, testCase.tc), "", "")
			if recorder.Code != http.StatusNotFound {
				t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
			}
			var failure wireFailure
			if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
				t.Fatalf("decode failure: %v", err)
			}
			if failure.Error == nil || failure.Error.Code != CodeNotFound {
				t.Fatalf("failure = %+v, want not_found", failure)
			}
			if strings.Contains(recorder.Body.String(), entry.RequestID) ||
				strings.Contains(recorder.Body.String(), "tenant-a") && testCase.name == "foreign tenant" {
				t.Fatalf("a mismatched read released row content: %s", recorder.Body.String())
			}
		})
	}

	// A missing row for the right caller is also not_found.
	recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+"bpj_missing", fixture.secret, fixture.envelopeHeader(t), "", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing row: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestJournalHTTPLoopbackMethodAndPathContract(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	path := WireJournalPrefix + entry.JournalID

	if recorder := fixture.do(t, http.MethodGet, path, fixture.secret, fixture.envelopeHeader(t),
		"evil.example", ""); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := fixture.do(t, http.MethodGet, path, fixture.secret, fixture.envelopeHeader(t),
		"", "198.51.100.7:4444"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := fixture.do(t, http.MethodPost, path, fixture.secret, fixture.envelopeHeader(t), "", ""); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST journal route: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+"a/b", fixture.secret, fixture.envelopeHeader(t), "", ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("multi-segment journal id: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := fixture.do(t, http.MethodGet, "/v1/browser-port/v1/other", fixture.secret, fixture.envelopeHeader(t), "", ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("foreign route: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// An overlong journal id is invalid_request, not a store lookup.
	if recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+strings.Repeat("j", 257), fixture.secret, fixture.envelopeHeader(t), "", ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("overlong journal id: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

// TestJournalHTTPCommandThenJournalReadSameEnvelope proves the real sidecar
// flow: one trusted tool call signs one envelope, its command POST returns
// unknown_outcome with a journalId (consuming the nonce), and the follow-up
// journal GET with that same envelope still reads the row. Replaying the
// command POST with the consumed envelope stays refused, and a mismatched
// binding stays not_found.
func TestJournalHTTPCommandThenJournalReadSameEnvelope(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)

	// A prior tool call opened a lease on the pay page.
	openEnvelope := fixture.envelopeForToolCall(t, "tool-call-open")
	openRecorder := fixture.postCommand(t, "req-open", CommandOpen, "", openEnvelope, map[string]any{
		"url": "https://mock.example/pay",
	})
	if openRecorder.Code != http.StatusOK {
		t.Fatalf("open status %d: %s", openRecorder.Code, openRecorder.Body.String())
	}
	var openResult wireResponse
	if err := json.Unmarshal(openRecorder.Body.Bytes(), &openResult); err != nil {
		t.Fatalf("decode open: %v", err)
	}
	if openResult.Outcome != OutcomeOK || openResult.LeaseID == "" {
		t.Fatalf("open result = %+v", openResult.Result)
	}

	// The trusted tool call under test signs one envelope and sends the
	// side-effecting click that returns unknown_outcome + journalId.
	clickEnvelope := fixture.envelopeForToolCall(t, "tool-call-1")
	clickRecorder := fixture.postCommand(t, "req-click", CommandClick, openResult.LeaseID, clickEnvelope,
		map[string]any{"selector": "#pay"})
	if clickRecorder.Code != http.StatusOK {
		t.Fatalf("click status %d: %s", clickRecorder.Code, clickRecorder.Body.String())
	}
	var clickResult wireResponse
	if err := json.Unmarshal(clickRecorder.Body.Bytes(), &clickResult); err != nil {
		t.Fatalf("decode click: %v", err)
	}
	if clickResult.Outcome != OutcomeUnknownOutcome || clickResult.JournalID == "" {
		t.Fatalf("click result = %+v", clickResult.Result)
	}

	// The same tool call now reads the journalId it just produced, reusing the
	// envelope whose nonce the command POST consumed.
	readRecorder := fixture.do(t, http.MethodGet, WireJournalPrefix+clickResult.JournalID,
		fixture.secret, clickEnvelope, "", "")
	if readRecorder.Code != http.StatusOK {
		t.Fatalf("journal read after command: status %d: %s", readRecorder.Code, readRecorder.Body.String())
	}
	var response journalHTTPResponse
	if err := json.Unmarshal(readRecorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode journal: %v (%s)", err, readRecorder.Body.String())
	}
	if response.V != WireVersion || response.Journal.JournalID != clickResult.JournalID ||
		response.Journal.TenantID != "tenant-a" || response.Journal.BotID != "bot-1" ||
		response.Journal.ToolCallID != "tool-call-1" || response.Journal.Command != CommandClick ||
		response.Journal.Outcome != OutcomeUnknownOutcome ||
		response.Journal.AccountRef != "acct-alpha" || response.Journal.ProfileRef != "profile-alpha" {
		t.Fatalf("journal response = %+v", response)
	}
	for _, forbidden := range []string{"secret page", "hunter2", "blob:", "tok-live", "Bearer", "<html>", "Confirm payment"} {
		if strings.Contains(readRecorder.Body.String(), forbidden) {
			t.Fatalf("journal response leaked %q: %s", forbidden, readRecorder.Body.String())
		}
	}

	// The command POST stays single-use: replaying it with the consumed envelope
	// is refused, even after the idempotent read succeeded.
	replay := fixture.postCommand(t, "req-replay", CommandClick, openResult.LeaseID, clickEnvelope,
		map[string]any{"selector": "#pay"})
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("replayed command POST: status %d: %s", replay.Code, replay.Body.String())
	}

	// A different tool-call binding with the same tenant/Bot/account/session is
	// still refused and releases no row content.
	foreignEnvelope := fixture.envelopeForToolCall(t, "tool-call-other")
	foreignRead := fixture.do(t, http.MethodGet, WireJournalPrefix+clickResult.JournalID,
		fixture.secret, foreignEnvelope, "", "")
	if foreignRead.Code != http.StatusNotFound {
		t.Fatalf("foreign binding read: status %d: %s", foreignRead.Code, foreignRead.Body.String())
	}
	if strings.Contains(foreignRead.Body.String(), clickResult.JournalID) {
		t.Fatalf("foreign read leaked journal content: %s", foreignRead.Body.String())
	}
}

func TestJournalHTTPAuditsReadsWithIdentifiersOnly(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+entry.JournalID, fixture.secret, fixture.envelopeHeader(t), "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	events := fixture.audit.Events()
	found := findAuditEvent(events, func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeCaller && event.JournalID == entry.JournalID
	})
	if found == nil {
		t.Fatalf("no caller journal read audit row; events=%+v", events)
	}
	assertAuditIdentity(t, *found, "tenant-a", "bot-1", "account-1", "session-1",
		"tool-call-1", "acct-alpha", "profile-alpha")
	if found.PluginID != "lens" || found.Outcome != OutcomeOK {
		t.Fatalf("audit read row = %+v", found)
	}
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"secret page", "hunter2", "blob:", "tok-live", "Bearer"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("journal read audit leaked %q: %s", forbidden, raw)
		}
	}

	// A foreign read is audited as not_found and releases no data.
	foreign := fixture.signer
	foreignEnvelope, err := foreign.Sign(context.Background(), plugincontext.Principal{
		TenantID: "tenant-a", BotID: "bot-other", AccountID: "account-1",
		SessionID: "session-1", ToolCallID: "tool-call-1",
		Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: "lens", Tool: "browser"})
	if err != nil {
		t.Fatalf("sign foreign: %v", err)
	}
	foreignRaw, err := plugincontext.MarshalEnvelope(foreignEnvelope)
	if err != nil {
		t.Fatalf("marshal foreign: %v", err)
	}
	if recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+entry.JournalID, fixture.secret, string(foreignRaw), "", ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("foreign read: status %d: %s", recorder.Code, recorder.Body.String())
	}
	failed := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeCaller && event.Outcome == OutcomeFailed &&
			event.JournalID == entry.JournalID && event.BotID == "bot-other"
	})
	if failed == nil || failed.ErrorCode != CodeNotFound {
		t.Fatalf("foreign read audit = %+v", failed)
	}
}

func TestJournalHTTPFailsClosedOnAuditOrJournalFailure(t *testing.T) {
	fixture := newJournalHTTPFixture(t, true)
	entry := fixture.recordEntry(t)
	fixture.audit.SetFailure(errors.New("audit down"))
	recorder := fixture.do(t, http.MethodGet, WireJournalPrefix+entry.JournalID, fixture.secret, fixture.envelopeHeader(t), "", "")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("audit down: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), entry.JournalID) || strings.Contains(recorder.Body.String(), "tenant-a") {
		t.Fatalf("audit failure released journal data: %s", recorder.Body.String())
	}
	var failure wireFailure
	if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode failure: %v", err)
	}
	if failure.Error == nil || failure.Error.Code != CodeAdapterUnavailable || failure.Error.Retryable {
		t.Fatalf("audit failure error = %+v", failure.Error)
	}

	// No journal wired: fail closed with adapter_unavailable, never 404 or an
	// empty success.
	unwired := newJournalHTTPFixture(t, false)
	unwiredRecorder := unwired.do(t, http.MethodGet, WireJournalPrefix+entry.JournalID, unwired.secret, unwired.envelopeHeader(t), "", "")
	if unwiredRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired journal: status %d: %s", unwiredRecorder.Code, unwiredRecorder.Body.String())
	}
}

func TestJournalHTTPErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   ErrorCode
	}{
		{"not found", ErrJournalNotFound, http.StatusNotFound, CodeNotFound},
		{"invalid request", ErrJournalRequest, http.StatusBadRequest, CodeInvalidRequest},
		{"unavailable", ErrJournalUnavailable, http.StatusServiceUnavailable, CodeAdapterUnavailable},
		{"store failure", errors.New("store down"), http.StatusServiceUnavailable, CodeAdapterUnavailable},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeJournalHTTPFailure(recorder, testCase.err)
			if recorder.Code != testCase.status {
				t.Fatalf("status %d, want %d", recorder.Code, testCase.status)
			}
			var failure wireFailure
			if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if failure.Error == nil || failure.Error.Code != testCase.code {
				t.Fatalf("failure = %+v", failure.Error)
			}
		})
	}
}
