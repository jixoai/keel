package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// Host-side integration tests for keel-browser-port 1.3: the wire route is an
// explicit edge bypass evaluated before machinePrincipal, mounted beside the
// board bridge, and authenticated by the per-process secret plus the signed
// invocation envelope. The tests drive the real auth controller, the real wire
// handler and an explicit test adapter; no database is needed because a
// successful bypass never resolves a keel principal, and every refused non-edge
// request is rejected before a store lookup.

const browserPortTestEnvelopeSecret = "browser-port-test-envelope-secret-0123456789"

func browserPortTestManifest() *pluginpkg.Manifest {
	return &pluginpkg.Manifest{
		ID:   "lens.sidecar",
		Kind: pluginpkg.KindSidecar,
		Provides: pluginpkg.Provides{
			Tools: []string{"browser"},
		},
		TrustedContext: pluginpkg.TrustedContext{
			Tools: []string{"browser"},
		},
		Entry: pluginpkg.Entry{
			Env: []string{browserPortEnvURL, browserPortEnvSecret},
		},
	}
}

func browserPortTestAudience(t *testing.T) plugincontext.Audience {
	t.Helper()
	audience, configured, err := browserPortAudienceFromManifests([]*pluginpkg.Manifest{browserPortTestManifest()})
	if err != nil || !configured {
		t.Fatalf("test manifest audience: configured=%v err=%v", configured, err)
	}
	return audience
}

type browserPortHost struct {
	handler  http.Handler
	wiring   *browserPortWiring
	signer   *plugincontext.Signer
	audience plugincontext.Audience
	audit    *browserport.MemoryAudit
	// reached records whether the request reached the mux at all. The wire path
	// is the only route allowed to reach it without a keel principal.
	reached *bool
}

// browserPortTestAuditor builds the in-memory audit seam the host-side tests
// pass to the win; production uses the auth_events adapter.
func browserPortTestAuditor(t *testing.T) (*browserport.Auditor, *browserport.MemoryAudit) {
	t.Helper()
	store := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(store)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	return auditor, store
}

func newBrowserPortHost(t *testing.T, enabled, mock bool) *browserPortHost {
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
	audience := browserPortTestAudience(t)
	auditor, auditStore := browserPortTestAuditor(t)
	wiring, err := newBrowserPortWiringForServe(mock, verifier, audience, auditor, nil)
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
		handler:  controller.wrap(next),
		wiring:   wiring,
		signer:   signer,
		audience: audience,
		audit:    auditStore,
		reached:  &reached,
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
	return invocationForEnvelope(t, envelope)
}

func invocationForEnvelope(t *testing.T, envelope plugincontext.Envelope) json.RawMessage {
	t.Helper()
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
		Invocation: h.envelope(t, h.audience),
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
		{http.MethodPost, browserPortPath, true},
		{http.MethodGet, browserPortPath, false},
		{http.MethodPost, browserPortPath + "/", false},
		{http.MethodPost, "/v1/browser-port/v1/journal/journal-1", false},
		{http.MethodPost, "/v1/board/sync/bridge/telegram/events", false},
	}
	for _, tc := range cases {
		if got := browserPortRoute(tc.method, tc.path); got != tc.want {
			t.Fatalf("browserPortRoute(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestBrowserPortAudienceFromManifests(t *testing.T) {
	matching := func() *pluginpkg.Manifest { return browserPortTestManifest() }

	cases := []struct {
		name      string
		manifests func() []*pluginpkg.Manifest
		wantOK    bool
		want      plugincontext.Audience
		wantErr   bool
	}{
		{name: "none"},
		{name: "non-sidecar", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.Kind = pluginpkg.KindInProcess
			return []*pluginpkg.Manifest{m}
		}},
		{name: "only one env name", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.Entry.Env = []string{browserPortEnvURL}
			return []*pluginpkg.Manifest{m}
		}},
		{name: "derived local tool", manifests: func() []*pluginpkg.Manifest {
			return []*pluginpkg.Manifest{matching()}
		}, wantOK: true, want: browserPortAudienceForTest()},
		{name: "qualified trusted tool", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.TrustedContext.Tools = []string{m.ID + ".browser"}
			return []*pluginpkg.Manifest{m}
		}, wantOK: true, want: browserPortAudienceForTest()},
		{name: "no trusted tool", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.TrustedContext.Tools = nil
			return []*pluginpkg.Manifest{m}
		}, wantErr: true},
		{name: "ambiguous trusted tool", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.TrustedContext.Tools = []string{"browser", "download"}
			return []*pluginpkg.Manifest{m}
		}, wantErr: true},
		{name: "trusted tool not provided", manifests: func() []*pluginpkg.Manifest {
			m := matching()
			m.Provides.Tools = nil
			return []*pluginpkg.Manifest{m}
		}, wantErr: true},
		{name: "two sidecars", manifests: func() []*pluginpkg.Manifest {
			second := matching()
			second.ID = "other.sidecar"
			return []*pluginpkg.Manifest{matching(), second}
		}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var manifests []*pluginpkg.Manifest
			if tc.manifests != nil {
				manifests = tc.manifests()
			}
			audience, ok, err := browserPortAudienceFromManifests(manifests)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want an error, got ok=%v audience=%+v", ok, audience)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tc.wantOK || audience != tc.want {
				t.Fatalf("ok=%v audience=%+v, want ok=%v audience=%+v", ok, audience, tc.wantOK, tc.want)
			}
		})
	}
}

func browserPortAudienceForTest() plugincontext.Audience {
	return plugincontext.Audience{PluginID: "lens.sidecar", Tool: "browser"}
}

func TestBrowserPortHostAuditsCommands(t *testing.T) {
	host := newBrowserPortHost(t, true, true)
	recorder := host.do(t, http.MethodPost, browserPortPath, host.openCall(t),
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750")
	if recorder.Code != http.StatusOK {
		t.Fatalf("open status %d: %s", recorder.Code, recorder.Body.String())
	}
	var opened struct {
		LeaseID string `json:"leaseId"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &opened); err != nil || opened.LeaseID == "" {
		t.Fatalf("open body: %s err=%v", recorder.Body.String(), err)
	}

	var command, acquire *browserport.AuditEvent
	events := host.audit.Events()
	for index := range events {
		event := &events[index]
		if event.Kind == browserport.AuditKindCommand && event.Command == browserport.CommandOpen {
			command = event
		}
		if event.Kind == browserport.AuditKindLease && event.Operation == browserport.AuditOperationAcquire {
			acquire = event
		}
	}
	if command == nil || command.TenantID != "tenant-a" || command.BotID != "bot-1" ||
		command.RequestID != "req-open" || command.Outcome != browserport.OutcomeOK {
		t.Fatalf("host command audit = %+v", command)
	}
	if acquire == nil || acquire.LeaseID != opened.LeaseID {
		t.Fatalf("host acquire audit = %+v", acquire)
	}

	// The host wiring is fail-closed: a ledger failure withholds the result.
	host.audit.SetFailure(errors.New("audit ledger down"))
	heartbeat := browserPortWireCall{
		V: 1, RequestID: "req-heartbeat", Command: "heartbeat", LeaseID: opened.LeaseID,
		AccountRef: "acct-alpha", ProfileRef: "profile-alpha", DeadlineMs: 30000,
		Invocation: host.envelope(t, host.audience), Args: map[string]any{},
	}
	recorder = host.do(t, http.MethodPost, browserPortPath, heartbeat,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("audit failure status %d: %s", recorder.Code, recorder.Body.String())
	}
	host.audit.SetFailure(nil)
	heartbeat.Invocation = host.envelope(t, host.audience)
	if recorder := host.do(t, http.MethodPost, browserPortPath, heartbeat,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusOK {
		t.Fatalf("heartbeat after recovery status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortEdgeBypassReachesTheMock(t *testing.T) {
	host := newBrowserPortHost(t, true, true)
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

func TestBrowserPortProductionWiringFailsClosed(t *testing.T) {
	host := newBrowserPortHost(t, true, false)
	recorder := host.do(t, http.MethodPost, browserPortPath, host.openCall(t),
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var result struct {
		Outcome string `json:"outcome"`
		Error   *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode result: %v (%s)", err, recorder.Body.String())
	}
	if result.Outcome != string(browserport.OutcomeFailed) || result.Error == nil ||
		result.Error.Code != string(browserport.CodeAdapterUnavailable) {
		t.Fatalf("production wiring must fail closed: %+v", result)
	}
}

func TestBrowserPortEdgeBypassRefusesWrongFactors(t *testing.T) {
	host := newBrowserPortHost(t, true, true)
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

	foreignTool := host.openCall(t)
	foreignTool.Invocation = host.envelope(t, plugincontext.Audience{PluginID: host.audience.PluginID, Tool: "other-tool"})
	if recorder := host.do(t, http.MethodPost, browserPortPath, foreignTool,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("foreign tool: status %d: %s", recorder.Code, recorder.Body.String())
	}

	foreignPlugin := host.openCall(t)
	foreignPlugin.Invocation = host.envelope(t, plugincontext.Audience{PluginID: "other.sidecar", Tool: host.audience.Tool})
	if recorder := host.do(t, http.MethodPost, browserPortPath, foreignPlugin,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("foreign plugin: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortEdgeBypassRefusesSessionAndBotKeys(t *testing.T) {
	host := newBrowserPortHost(t, true, true)
	for _, bearer := range []string{"keel_bot_abcdef", "keel_sess_abcdef"} {
		recorder := host.do(t, http.MethodPost, browserPortPath, host.openCall(t),
			bearer, "127.0.0.1:54321", "127.0.0.1:13750")
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d: %s", bearer, recorder.Code, recorder.Body.String())
		}
		var failure struct {
			V     int `json:"v"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
			t.Fatalf("%s: decode wire failure: %v", bearer, err)
		}
		if failure.V != browserport.WireVersion || failure.Error.Code != string(browserport.CodePolicyDenied) {
			t.Fatalf("%s: reached the wrong auth path: %+v", bearer, failure)
		}
	}
}

func TestBrowserPortEdgeBypassRefusesNonLoopback(t *testing.T) {
	host := newBrowserPortHost(t, true, true)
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
	host := newBrowserPortHost(t, true, true)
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
	host := newBrowserPortHost(t, false, true)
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
	host := newBrowserPortHost(t, true, true)
	call := host.openCall(t)
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	send := func(method, path, requestHost, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Host = requestHost
		req.RemoteAddr = remoteAddr
		req.Header.Set("Authorization", "Bearer "+host.wiring.secret)
		recorder := httptest.NewRecorder()
		host.wiring.handler.ServeHTTP(recorder, req)
		return recorder
	}
	// The handler keeps its own Host and peer checks even when mounted without
	// the edge.
	if recorder := send(http.MethodPost, browserPortPath, "127.0.0.1:13750", "198.51.100.7:4444"); recorder.Code != http.StatusForbidden {
		t.Fatalf("handler non-loopback peer: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := send(http.MethodPost, browserPortPath, "evil.example", "127.0.0.1:54321"); recorder.Code != http.StatusForbidden {
		t.Fatalf("handler non-loopback Host: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := send(http.MethodGet, browserPortPath, "127.0.0.1:13750", "127.0.0.1:54321"); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("handler non-POST: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := send(http.MethodPost, "/v1/browser-port/v1/other", "127.0.0.1:13750", "127.0.0.1:54321"); recorder.Code != http.StatusNotFound {
		t.Fatalf("handler foreign path: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortEnvelopeIsSingleUseAcrossCallbackAndWire(t *testing.T) {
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
	audience := browserPortTestAudience(t)
	auditor, auditStore := browserPortTestAuditor(t)
	wiring, err := newBrowserPortWiring(verifier, browserport.NewMock(browserport.DefaultMockConfig()), audience, auditor, nil, "mock")
	if err != nil {
		t.Fatalf("browser port wiring: %v", err)
	}
	callback, err := startPluginContextCallback(signer, []byte(browserPortTestEnvelopeSecret), registry, uuid.New(), &callbackAuditLog{}, discardLogger())
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		callback.Close(ctx)
	})
	host := &browserPortHost{handler: wiring.handler, wiring: wiring, signer: signer, audience: audience, audit: auditStore}
	sign := func() plugincontext.Envelope {
		envelope, err := signer.Sign(context.Background(), plugincontext.Principal{
			TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
			SessionID: "session-1", ToolCallID: "tool-call-1",
			Permissions: []string{"browser.use"},
		}, audience)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return envelope
	}
	callbackVerify := func(envelope plugincontext.Envelope) *httptest.ResponseRecorder {
		token, err := plugincontext.Token(envelope)
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		body, err := json.Marshal(map[string]any{
			"token": token, "pluginId": audience.PluginID, "tool": audience.Tool,
		})
		if err != nil {
			t.Fatalf("marshal callback body: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, callback.URL(), bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("Authorization", "Bearer "+callback.Secret())
		recorder := httptest.NewRecorder()
		callback.server.Handler.ServeHTTP(recorder, req)
		return recorder
	}

	// callback consumes first: the wire must reject the same envelope.
	first := sign()
	if recorder := callbackVerify(first); recorder.Code != http.StatusOK {
		t.Fatalf("callback first: status %d: %s", recorder.Code, recorder.Body.String())
	}
	firstCall := host.openCall(t)
	firstCall.Invocation = invocationForEnvelope(t, first)
	if recorder := host.do(t, http.MethodPost, browserPortPath, firstCall,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wire after callback: status %d: %s", recorder.Code, recorder.Body.String())
	}

	// wire consumes first: the callback must reject the same envelope.
	second := sign()
	secondCall := host.openCall(t)
	secondCall.Invocation = invocationForEnvelope(t, second)
	if recorder := host.do(t, http.MethodPost, browserPortPath, secondCall,
		host.wiring.secret, "127.0.0.1:54321", "127.0.0.1:13750"); recorder.Code != http.StatusOK {
		t.Fatalf("wire first: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder := callbackVerify(second); recorder.Code != http.StatusConflict {
		t.Fatalf("callback after wire: status %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestBrowserPortRequiresAuditWriter(t *testing.T) {
	registry := plugincontext.NewKeyRegistry([]string{"browser.use"})
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   []byte(browserPortTestEnvelopeSecret),
		Registry: registry,
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	if _, err := newBrowserPortWiringForServe(false, verifier, browserPortTestAudience(t), nil, nil); err == nil {
		t.Fatal("a browser port wiring without an audit writer was accepted")
	}
}

func TestBrowserPortRequiresLeaseEventDrainer(t *testing.T) {
	registry := plugincontext.NewKeyRegistry([]string{"browser.use"})
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   []byte(browserPortTestEnvelopeSecret),
		Registry: registry,
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	auditor, _ := browserPortTestAuditor(t)
	if _, err := newBrowserPortWiring(verifier, statelessTestPort{}, browserPortTestAudience(t), auditor, nil, "real"); err == nil {
		t.Fatal("a stateful adapter without lease event draining was accepted")
	}
}

type statelessTestPort struct{}

func (statelessTestPort) Execute(context.Context, browserport.Request) browserport.Result {
	return browserport.Result{Outcome: browserport.OutcomeFailed, Error: &browserport.Error{Code: browserport.CodeAdapterUnavailable}}
}

func (statelessTestPort) Heartbeat(context.Context, browserport.Invocation, browserport.AccountRef, browserport.ProfileRef, string) (browserport.LeaseInfo, *browserport.Error) {
	return browserport.LeaseInfo{}, &browserport.Error{Code: browserport.CodeAdapterUnavailable}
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
	auditor, _ := browserPortTestAuditor(t)
	first, err := newBrowserPortWiringForServe(true, verifier, browserPortTestAudience(t), auditor, nil)
	if err != nil {
		t.Fatalf("first wiring: %v", err)
	}
	second, err := newBrowserPortWiringForServe(true, verifier, browserPortTestAudience(t), auditor, nil)
	if err != nil {
		t.Fatalf("second wiring: %v", err)
	}
	if first.secret == "" || first.secret == second.secret {
		t.Fatalf("per-process secrets must be non-empty and distinct (firstLen=%d secondLen=%d equal=%v)",
			len(first.secret), len(second.secret), first.secret == second.secret)
	}
}
