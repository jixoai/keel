package main

// Host-side integration tests for the caller journal read route
// (GET /v1/browser-port/v1/journal/{journalId}): the route is the same
// edge-bypass surface as the command POST (loopback Host/peer, per-process
// secret, host-signed envelope), mounted on the API mux when the BrowserPort
// wire is armed, and never reachable without both factors.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/plugincontext"
)

type journalHost struct {
	handler  http.Handler
	wiring   *browserPortWiring
	signer   *plugincontext.Signer
	audience plugincontext.Audience
	audit    *browserport.MemoryAudit
	entry    browserport.JournalEntry
}

func newJournalHost(t *testing.T, enabled bool) *journalHost {
	t.Helper()
	registry := plugincontext.NewKeyRegistry([]string{"browser.use"})
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{
		Secret:   []byte(browserPortTestEnvelopeSecret),
		Registry: registry,
		TTL:      time.Minute,
	})
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   []byte(browserPortTestEnvelopeSecret),
		Registry: registry,
		Replay:   signer.Replay(),
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	auditor, auditStore := browserPortTestAuditor(t)
	journal := newMemoryJournalForTest(t, auditor)
	audience := browserPortTestAudience(t)
	wiring, err := newBrowserPortWiringForServe(true, verifier, audience, auditor, journal)
	if err != nil {
		t.Fatalf("browser port wiring: %v", err)
	}
	invocation := browserport.Invocation{
		TenantID: uuid.New().String(), BotID: "bot-1", AccountID: uuid.New().String(),
		SessionID: uuid.New().String(), ToolCallID: "tool-call-1", PluginID: "lens",
	}
	entry, err := journal.RecordUnknown(context.Background(), invocation, "req-1", browserport.Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: browserport.CommandClick, LeaseID: "lease-1",
	}, browserport.Result{
		Outcome: browserport.OutcomeUnknownOutcome, Attempted: true,
		Evidence: browserport.Evidence{
			HTML:       "<html><body>secret page body</body></html>",
			HTMLRef:    "blob:sha256:deadbeef",
			HTMLSha256: strings.Repeat("a", 64),
		},
	})
	if err != nil {
		t.Fatalf("record unknown: %v", err)
	}
	auditStore.Reset()

	next := http.NewServeMux()
	next.Handle(browserPortPath, wiring.handler)
	next.Handle(browserport.WireJournalPrefix, browserJournalHandler(wiring.wire))
	next.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	controller := &authController{
		cfg: authConfig{
			Mode:               authModeRequired,
			TenantID:           uuid.New(),
			BrowserPortEnabled: enabled,
		},
		logger:  discardLogger(),
		service: auth.NewService(nil, uuid.New()),
	}
	return &journalHost{
		handler:  controller.wrap(next),
		wiring:   wiring,
		signer:   signer,
		audience: audience,
		audit:    auditStore,
		entry:    entry,
	}
}

func (h *journalHost) envelope(t *testing.T, toolCallID string) string {
	t.Helper()
	envelope, err := h.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID: h.entry.TenantID, BotID: h.entry.BotID, AccountID: h.entry.AccountID,
		SessionID: h.entry.SessionID, ToolCallID: toolCallID,
		Permissions: []string{"browser.use"},
	}, h.audience)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := plugincontext.MarshalEnvelope(envelope)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return string(raw)
}

func (h *journalHost) do(t *testing.T, method, path, secret, envelopeJSON, host, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Host = "127.0.0.1:13750"
	req.RemoteAddr = "127.0.0.1:54321"
	if host != "" {
		req.Host = host
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if envelopeJSON != "" {
		req.Header.Set(browserport.WireInvocationHeader, envelopeJSON)
	}
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, req)
	return recorder
}

func TestBrowserPortJournalEdgeBypassReadsOwnRow(t *testing.T) {
	host := newJournalHost(t, true)
	recorder := host.do(t, http.MethodGet, browserport.WireJournalPrefix+host.entry.JournalID,
		host.wiring.secret, host.envelope(t, host.entry.ToolCallID), "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		V       int                      `json:"v"`
		Journal browserport.JournalEntry `json:"journal"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v (%s)", err, recorder.Body.String())
	}
	if response.V != browserport.WireVersion || response.Journal.JournalID != host.entry.JournalID ||
		response.Journal.AccountRef != host.entry.AccountRef ||
		response.Journal.ProfileRef != host.entry.ProfileRef ||
		response.Journal.TenantID != host.entry.TenantID {
		t.Fatalf("journal response = %+v", response)
	}
	if strings.Contains(recorder.Body.String(), "secret page") ||
		strings.Contains(recorder.Body.String(), "blob:") {
		t.Fatalf("response leaked page content: %s", recorder.Body.String())
	}
	// The read wrote a caller-scoped audit row.
	found := false
	for _, event := range host.audit.Events() {
		if event.Kind == browserport.AuditKindJournal && event.Operation == browserport.AuditOperationRead &&
			event.Scope == browserport.AuditScopeCaller && event.JournalID == host.entry.JournalID {
			found = true
		}
	}
	if !found {
		t.Fatalf("no caller journal read audit row: %+v", host.audit.Events())
	}
}

func TestBrowserPortJournalEdgeBypassRefusesWrongBindingAndFactors(t *testing.T) {
	host := newJournalHost(t, true)
	path := browserport.WireJournalPrefix + host.entry.JournalID

	// A foreign tool-call binding (same tenant/Bot/account/session) is 404 and
	// releases no row content.
	recorder := host.do(t, http.MethodGet, path, host.wiring.secret,
		host.envelope(t, "tool-call-foreign"), "", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("foreign binding: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), host.entry.JournalID) ||
		strings.Contains(recorder.Body.String(), host.entry.TenantID) {
		t.Fatalf("foreign binding leaked row content: %s", recorder.Body.String())
	}
	// Missing secret / missing envelope / wrong audience are refused at the edge
	// before the mux.
	foreignEnvelope, err := host.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID: host.entry.TenantID, BotID: host.entry.BotID, AccountID: host.entry.AccountID,
		SessionID: host.entry.SessionID, ToolCallID: host.entry.ToolCallID,
		Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: host.audience.PluginID, Tool: "other-tool"})
	if err != nil {
		t.Fatalf("sign foreign audience: %v", err)
	}
	foreignRaw, err := plugincontext.MarshalEnvelope(foreignEnvelope)
	if err != nil {
		t.Fatalf("marshal foreign audience: %v", err)
	}
	cases := []struct {
		name, secret, envelope string
	}{
		{"missing secret", "", host.envelope(t, host.entry.ToolCallID)},
		{"missing envelope", host.wiring.secret, ""},
		{"foreign audience", host.wiring.secret, string(foreignRaw)},
	}
	for _, testCase := range cases {
		recorder := host.do(t, http.MethodGet, path, testCase.secret, testCase.envelope, "", "")
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d: %s", testCase.name, recorder.Code, recorder.Body.String())
		}
	}
	// Non-loopback Host/peer is refused before the secret is read.
	if recorder := host.do(t, http.MethodGet, path, host.wiring.secret,
		host.envelope(t, host.entry.ToolCallID), "evil.example", ""); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := host.do(t, http.MethodGet, path, host.wiring.secret,
		host.envelope(t, host.entry.ToolCallID), "", "198.51.100.7:4444"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortJournalEdgeBypassDisabledAndPathScope(t *testing.T) {
	// An unarmed host leaves the journal path on the normal session edge.
	disabled := newJournalHost(t, false)
	if recorder := disabled.do(t, http.MethodGet, browserport.WireJournalPrefix+disabled.entry.JournalID,
		disabled.wiring.secret, disabled.envelope(t, disabled.entry.ToolCallID), "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("disabled journal route: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// The bypass covers GET journal reads only: POST journal and GET commands
	// stay on the normal auth edge.
	enabled := newJournalHost(t, true)
	if recorder := enabled.do(t, http.MethodPost, browserport.WireJournalPrefix+enabled.entry.JournalID,
		enabled.wiring.secret, enabled.envelope(t, enabled.entry.ToolCallID), "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("POST journal route: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := browserPortRoute(http.MethodGet, browserport.WireJournalPrefix+enabled.entry.JournalID); !got {
		t.Fatal("the route detector does not cover the caller journal GET")
	}
	if got := browserPortRoute(http.MethodGet, browserPortPath); got {
		t.Fatal("the route detector covers GET on the command path")
	}
	if got := browserPortRoute(http.MethodPost, browserport.WireJournalPrefix+"x"); got {
		t.Fatal("the route detector covers POST on the journal path")
	}
}
