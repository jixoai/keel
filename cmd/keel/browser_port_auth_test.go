package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/plugincontext"
)

// Host-side integration tests for keel-browser-port 1.3: the wire route is an
// explicit edge bypass evaluated before machinePrincipal, mounted beside the
// board bridge, and authenticated by the per-process secret plus the signed
// invocation envelope. The tests drive the real auth controller, the real wire
// handler and the in-process mock; no database is needed because a successful
// bypass never resolves a keel principal, and every refused non-edge request is
// rejected before a store lookup.

const browserPortTestEnvelopeSecret = "browser-port-test-envelope-secret-0123456789"

type browserPortHost struct {
	t       *testing.T
	handler http.Handler
	wiring  *browserPortWiring
	signer  *plugincontext.Signer
	// reached records whether the request reached the mux at all. The wire path
	// is the only route allowed to reach it without a keel principal.
	reached *bool
}

func newBrowserPortHost(t *testing.T, enabled bool) *browserPortHost {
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
	mock := browserport.NewMock(browserport.DefaultMockConfig())
	wiring, err := newBrowserPortWiring(verifier, mock)
	if err != nil {
		t.Fatalf("browser port wiring: %v", err)
	}
	reached := false
	next := http.NewServeMux()
	next.Handle(browserPortPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		wiring.handler.ServeHTTP(w, r)
	}))
	next.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusTeapot)
	})
	tenantID := uuid.MustParse("00000000-0000-0000-0000-00000000b001")
	controller := &authController{
		cfg: authConfig{
			Mode:               authModeRequired,
			TenantID:           tenantID,
			BrowserPortEnabled: enabled,
		},
		logger:  discardLogger(),
		service: auth.NewService(nil, tenantID),
	}
	return &browserPortHost{
		t:       t,
		handler: controller.wrap(next),
		wiring:  wiring,
		signer:  signer,
		reached: &reached,
	}
}

type browserPortWireCall struct {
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

func (h *browserPortHost) envelope(t *testing.T, audience plugincontext.Audience) json.RawMessage {
	t.Helper()
	envelope, err := h.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID:    "tenant-a",
		BotID:       "bot-1",
		AccountID:   "account-1",
		SessionID:   "session-1",
		ToolCallID:  "tool-call-1",
		Permissions: []string{"browser.use"},
	}, audience)
	if err != nil {
		t.Fatalf("sign envelope: %v", err)
	}
	raw, err := json.Marshal(map[string]json.RawMessage{plugincontext.EnvelopeKey: mustJSONBytes(t, envelope)})
	if err != nil {
		t.Fatalf("marshal invocation: %v", err)
	}
	return raw
}

func mustJSONBytes(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func (h *browserPortHost) openCall(t *testing.T) browserPortWireCall {
	t.Helper()
	return browserPortWireCall{
		V:          1,
		RequestID:  "req-open",
		Command:    "open",
		AccountRef: "acct-alpha",
		ProfileRef: "profile-alpha",
		DeadlineMs: 30000,
		Invocation: h.envelope(t, browserPortAudience),
		Args:       map[string]any{"url": "https://mock.example/dashboard"},
	}
}

func (h *browserPortHost) do(t *testing.T, method, path string, call browserPortWireCall, authHeader, remoteAddr, host string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Host = host
	req.RemoteAddr = remoteAddr
	if authHeader != "" {
		req.Header.Set("Authorization", "Bearer "+authHeader)
	}
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, req)
	return recorder
}

func decodeBrowserPortOutcome(t *testing.T, recorder *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	var result struct {
		Outcome string `json:"outcome"`
		LeaseID string `json:"leaseId"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode wire result: %v (%s)", err, recorder.Body.String())
	}
	return result.Outcome, result.LeaseID
}

func TestBrowserPortRouteIsOnePostPath(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, "/v1/browser-port/v1/commands", true},
		{http.MethodGet, "/v1/browser-port/v1/commands", false},
		{http.MethodPost, "/v1/browser-port/v1/commands/", false},
		{http.MethodPost, "/v1/browser-port/v1/journal/journal-1", false},
		{http.MethodPost, "/v1/board/sync/bridge/telegram/events", false},
	}
	for _, tc := range cases {
		if got := browserPortRoute(tc.method, tc.path); got != tc.want {
			t.Fatalf("browserPortRoute(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestBrowserPortEdgeBypassReachesTheMock(t *testing.T) {
	host := newBrowserPortHost(t, true)
	recorder := host.do(t, http.MethodPost, browserPortPath, host.openCall(t),
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	outcome, leaseID := decodeBrowserPortOutcome(t, recorder)
	if outcome != string(browserport.OutcomeOK) || leaseID == "" {
		t.Fatalf("outcome=%q leaseId=%q, want ok with a lease", outcome, leaseID)
	}
	if !*host.reached {
		t.Fatal("the wire handler did not reach the mounted route")
	}
}

func TestBrowserPortEdgeBypassRefusesWrongFactors(t *testing.T) {
	host := newBrowserPortHost(t, true)
	valid := host.openCall(t)

	if recorder := host.do(t, http.MethodPost, browserPortPath, valid,
		"wrong-secret-wrong-secret", "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// A wrong secret must not consume the one-time envelope; the same call with
	// the real secret still succeeds.
	if recorder := host.do(t, http.MethodPost, browserPortPath, valid,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusOK {
		t.Fatalf("correct secret after a wrong one: status %d: %s", recorder.Code, recorder.Body.String())
	}

	missingEnvelope := host.openCall(t)
	missingEnvelope.Invocation = nil
	if recorder := host.do(t, http.MethodPost, browserPortPath, missingEnvelope,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("missing envelope: status %d: %s", recorder.Code, recorder.Body.String())
	}

	foreignAudience := host.openCall(t)
	foreignAudience.Invocation = host.envelope(t, plugincontext.Audience{PluginID: "lens", Tool: "other-tool"})
	if recorder := host.do(t, http.MethodPost, browserPortPath, foreignAudience,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("foreign audience: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortEdgeBypassRefusesNonLoopback(t *testing.T) {
	host := newBrowserPortHost(t, true)
	call := host.openCall(t)

	// A non-loopback transport peer is refused before the secret is read.
	if recorder := host.do(t, http.MethodPost, browserPortPath, call,
		host.wiring.secret, "198.51.100.7:4444", "127.0.0.1:13750"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// A DNS-rebinding Host header is refused even when the peer is loopback.
	if recorder := host.do(t, http.MethodPost, browserPortPath, call,
		host.wiring.secret, "127.0.0.1:54321", "evil.example"); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortEdgeBypassDoesNotCoverOtherRoutes(t *testing.T) {
	host := newBrowserPortHost(t, true)
	call := host.openCall(t)

	// machinePrincipal answers an unknown bearer before the mock can see it.
	if recorder := host.do(t, http.MethodPost, "/v1/sessions", call,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("non-edge path: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if *host.reached {
		t.Fatal("a non-edge path reached the mux without a keel principal")
	}
	// The route detector accepts POST only; a GET is not an unauthenticated
	// surface and stays on machinePrincipal.
	*host.reached = false
	if recorder := host.do(t, http.MethodGet, browserPortPath, call,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("GET browser port path: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if *host.reached {
		t.Fatal("a GET reached the browser port handler without a keel principal")
	}
}

func TestBrowserPortEdgeBypassDisabledWithoutWiring(t *testing.T) {
	host := newBrowserPortHost(t, false)
	recorder := host.do(t, http.MethodPost, browserPortPath, host.openCall(t),
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("disabled route: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if *host.reached {
		t.Fatal("an unarmed host reached the browser port handler")
	}
}

func TestBrowserPortWireHandlerOwnsItsContract(t *testing.T) {
	host := newBrowserPortHost(t, true)
	call := host.openCall(t)
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	send := func(method, path, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:13750"
		req.RemoteAddr = remoteAddr
		req.Header.Set("Authorization", "Bearer "+host.wiring.secret)
		recorder := httptest.NewRecorder()
		host.wiring.handler.ServeHTTP(recorder, req)
		return recorder
	}
	// The handler keeps its own peer check even when mounted without the edge.
	if recorder := send(http.MethodPost, browserPortPath, "198.51.100.7:4444"); recorder.Code != http.StatusForbidden {
		t.Fatalf("handler non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := send(http.MethodGet, browserPortPath, "127.0.0.1:54321"); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("handler non-POST: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := send(http.MethodPost, "/v1/browser-port/v1/other", "127.0.0.1:54321"); recorder.Code != http.StatusNotFound {
		t.Fatalf("handler foreign path: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortSecretIsPerProcess(t *testing.T) {
	registry := plugincontext.NewKeyRegistry([]string{"browser.use"})
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   []byte(browserPortTestEnvelopeSecret),
		Registry: registry,
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	first, err := newMockBrowserPortWiring(verifier)
	if err != nil {
		t.Fatalf("first wiring: %v", err)
	}
	second, err := newMockBrowserPortWiring(verifier)
	if err != nil {
		t.Fatalf("second wiring: %v", err)
	}
	if first.secret == "" || first.secret == second.secret {
		t.Fatalf("per-process secrets must be non-empty and distinct (first=%q second=%q)", first.secret, second.secret)
	}
}
