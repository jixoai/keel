package plugincontext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type auditLog struct {
	entries []VerificationAudit
}

func (a *auditLog) record(entry VerificationAudit) { a.entries = append(a.entries, entry) }

func newTestService(t *testing.T, clock *fakeClock, signer *Signer, secret string, audit *auditLog) *VerificationService {
	t.Helper()
	verifier := newTestVerifier(t, clock, signer.Replay())
	var sink func(VerificationAudit)
	if audit != nil {
		sink = audit.record
	}
	service, err := NewVerificationService(VerificationOptions{
		Verifier:      verifier,
		ServiceSecret: secret,
		Audit:         sink,
		Now:           clock.Now,
	})
	if err != nil {
		t.Fatalf("NewVerificationService: %v", err)
	}
	return service
}

func signedToken(t *testing.T, signer *Signer) (Envelope, string) {
	t.Helper()
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	token, err := Token(envelope)
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	return envelope, token
}

func TestVerificationReturnsTheSignedPrincipal(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	envelope, token := signedToken(t, signer)

	response, err := service.Verify(context.Background(), VerifyRequest{
		Token: token, PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if response.Principal.AccountID != envelope.AccountID || response.Principal.SessionID != envelope.SessionID {
		t.Fatalf("principal = %+v, want the signed identity", response.Principal)
	}
	if response.PluginID != "demo.plugin" || response.Tool != "greet" || response.ToolCallID != "call-1" {
		t.Fatalf("audience = %+v", response)
	}
	if response.ExpiresAt != envelope.Exp {
		t.Fatalf("expiresAt = %d, want %d", response.ExpiresAt, envelope.Exp)
	}
	if len(audit.entries) != 1 || audit.entries[0].Result != VerifyResultOK {
		t.Fatalf("audit = %+v", audit.entries)
	}
	entry := audit.entries[0]
	if entry.TenantID == "" || entry.AccountID == "" || entry.SessionID == "" || entry.ToolCallID != "call-1" ||
		entry.PluginID != "demo.plugin" || entry.Tool != "greet" || entry.TokenID == "" {
		t.Fatalf("audit is missing correlation ids: %+v", entry)
	}
}

func TestVerificationRefusesReplayAndAuditsIt(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	_, token := signedToken(t, signer)
	request := VerifyRequest{Token: token, PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1"}

	if _, err := service.Verify(context.Background(), request); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := service.Verify(context.Background(), request); !errors.Is(err, ErrReplay) {
		t.Fatalf("second verify error = %v, want ErrReplay", err)
	}
	if len(audit.entries) != 2 {
		t.Fatalf("audit entries = %d, want 2", len(audit.entries))
	}
	if audit.entries[1].Result != VerifyResultRefused || audit.entries[1].Reason != CodeReplay {
		t.Fatalf("replay audit = %+v", audit.entries[1])
	}
}

func TestVerificationRefusesForeignPluginAndTool(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)

	for _, request := range []VerifyRequest{
		{PluginID: "other.plugin", Tool: "greet", ToolCallID: "call-1"},
		{PluginID: "demo.plugin", Tool: "other_tool", ToolCallID: "call-1"},
		{PluginID: "demo.plugin", Tool: "greet", ToolCallID: "other-call"},
	} {
		_, token := signedToken(t, signer)
		request.Token = token
		if _, err := service.Verify(context.Background(), request); !errors.Is(err, ErrAudience) {
			t.Fatalf("%s/%s: error = %v, want ErrAudience", request.PluginID, request.Tool, err)
		}
	}
	if len(audit.entries) != 3 || audit.entries[0].Result != VerifyResultRefused {
		t.Fatalf("audit = %+v", audit.entries)
	}
	// An audience mismatch never attributes the row to the token's plugin: the
	// verified PluginID stays empty and the claims are recorded separately.
	first := audit.entries[0]
	if first.PluginID != "" || first.Tool != "" || first.ToolCallID != "" {
		t.Fatalf("unverified audit attributed a plugin: %+v", first)
	}
	if first.ClaimedPluginID != "demo.plugin" || first.RequestedPluginID != "other.plugin" {
		t.Fatalf("claimed/requested ids = %+v", first)
	}
}

func TestVerificationRefusesExpiredToken(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	_, token := signedToken(t, signer)
	clock.Advance(31 * time.Second)
	if _, err := service.Verify(context.Background(), VerifyRequest{
		Token: token, PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1",
	}); !errors.Is(err, ErrExpired) {
		t.Fatalf("error = %v, want ErrExpired", err)
	}
	if last := audit.entries[len(audit.entries)-1]; last.Reason != CodeExpired {
		t.Fatalf("audit = %+v", last)
	}
}

func TestVerificationRequiresAudience(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	service := newTestService(t, clock, signer, "service-secret", nil)
	_, token := signedToken(t, signer)
	if _, err := service.Verify(context.Background(), VerifyRequest{Token: token}); !errors.Is(err, ErrAudience) {
		t.Fatalf("error = %v, want ErrAudience", err)
	}
}

func TestVerificationHTTPHandler(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	handler := service.Handler()

	_, token := signedToken(t, signer)
	body, _ := json.Marshal(VerifyRequest{Token: token, PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1"})

	post := func(remote, authorization string, payload []byte) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/v1/plugin-context/verify", bytes.NewReader(payload))
		request.RemoteAddr = remote
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if recorder := post("127.0.0.1:54321", "Bearer service-secret", body); recorder.Code != http.StatusOK {
		t.Fatalf("valid callback status = %d, body = %s", recorder.Code, recorder.Body.String())
	} else if strings.Contains(recorder.Body.String(), token) || strings.Contains(recorder.Body.String(), "sig") {
		t.Fatalf("the callback echoed the token or signature: %s", recorder.Body.String())
	}
	// The same token is single-use even over HTTP.
	if recorder := post("127.0.0.1:54321", "Bearer service-secret", body); recorder.Code != http.StatusConflict {
		t.Fatalf("replayed callback status = %d, want 409", recorder.Code)
	}
	if recorder := post("127.0.0.1:54321", "Bearer wrong", body); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret status = %d, want 401", recorder.Code)
	}
	if recorder := post("203.0.113.9:1234", "Bearer service-secret", body); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want 403", recorder.Code)
	}
	get := httptest.NewRequest(http.MethodGet, "/v1/plugin-context/verify", nil)
	get.RemoteAddr = "127.0.0.1:1"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, get)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", recorder.Code)
	}
	// Response bodies never echo the token or a signature. The audit row's
	// TokenID is a short hash id, never the token itself.
	for _, recorded := range audit.entries {
		serialized, err := json.Marshal(recorded)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(serialized), token) {
			t.Fatal("the audit row contains the token")
		}
		if recorded.TokenID == token {
			t.Fatalf("token id equals the token")
		}
	}
}

func TestVerificationWithoutServiceSecretFailsClosed(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	service := newTestService(t, clock, signer, "", nil)
	_, token := signedToken(t, signer)
	body, _ := json.Marshal(VerifyRequest{Token: token, PluginID: "demo.plugin", Tool: "greet"})
	request := httptest.NewRequest(http.MethodPost, "/v1/plugin-context/verify", bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:1"
	request.Header.Set("Authorization", "Bearer ")
	recorder := httptest.NewRecorder()
	service.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}

func TestDenialParsing(t *testing.T) {
	parsed, ok := ParseDenial(json.RawMessage(`{"code":"source_account_forbidden","message":"no","pluginId":"lens","tool":"search","toolCallId":"call-1"}`))
	if !ok {
		t.Fatal("a direct denial was not parsed")
	}
	if parsed.Code != "source_account_forbidden" || !errors.Is(parsed, ErrDenied) {
		t.Fatalf("denial = %+v", parsed)
	}
	if !strings.Contains(parsed.Error(), "call-1") {
		t.Fatalf("error = %q, want the correlation id", parsed.Error())
	}
	if _, ok := ParseDenial(json.RawMessage(`{"message":"no code"}`)); ok {
		t.Fatal("a denial without a code was accepted")
	}
	namespaced, ok := ParseDenial(json.RawMessage(`{"keel.denial":{"code":"denied","toolCallId":"call-2"}}`))
	if !ok || namespaced.ToolCallID != "call-2" {
		t.Fatalf("namespaced denial = %+v, ok = %v", namespaced, ok)
	}
}

func TestOversizedCallbackClaimsStayBoundedInAudit(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	_, token := signedToken(t, signer)
	long := strings.Repeat("x", 4096)
	_, err := service.Verify(context.Background(), VerifyRequest{
		Token: token, PluginID: long, Tool: "greet", ToolCallID: long,
	})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("error = %v, want ErrMalformed", err)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if len(entry.RequestedPluginID) > maxCallbackClaimBytes+len("…") ||
		len(entry.RequestedToolCallID) > maxCallbackClaimBytes+len("…") {
		t.Fatalf("audit claims were not bounded: %+v", entry)
	}
}

func TestNonPostCallbackProbeIsAudited(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	audit := &auditLog{}
	service := newTestService(t, clock, signer, "service-secret", audit)
	request := httptest.NewRequest(http.MethodGet, "/v1/plugin-context/verify", nil)
	request.RemoteAddr = "127.0.0.1:1"
	recorder := httptest.NewRecorder()
	service.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
	if len(audit.entries) != 1 || audit.entries[0].Reason != CodeMalformed {
		t.Fatalf("audit = %+v, want one malformed refusal", audit.entries)
	}
}
