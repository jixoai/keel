package main

// The local administrator session (change keel-local-admin, issue #148).
//
// These tests run on SQLite so they are not gated behind KEEL_TEST_DSN: they
// boot the real auth controller over a real store and drive the real
// middleware with explicit Host/RemoteAddr values, which is the only way to
// prove the loopback boundary without a second machine.
//
// What they pin:
//   - a fresh local-only deployment reports the local admin and can mint a
//     real session over loopback (no credential form);
//   - logout (and a password login) stick: anonymous loopback requests are
//     401 afterwards, across a controller restart;
//   - the explicit local-session bootstrap restores the local admin;
//   - a local session token, the plugin cookie and forged identity headers are
//     all refused on a non-loopback transport;
//   - auth=required has no local session at all (409) and rejects a local
//     session token (401);
//   - a bot key is never treated as the local admin.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

type localSessionEnv struct {
	t       *testing.T
	st      *store.Store
	tenant  uuid.UUID
	ctrl    *authController
	handler http.Handler
	server  *httptest.Server
	client  *http.Client
	secret  []byte
}

func newLocalSessionEnv(t *testing.T, mode authMode) *localSessionEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "local-auth.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "local-auth"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	env := &localSessionEnv{t: t, st: st, tenant: tenant, secret: testSecretKey()}
	var localAdmin auth.Principal
	if mode.usesLocalAdmin() {
		localAdmin, err = ensureLocalIdentity(ctx, st, tenant, discardLogger())
		if err != nil {
			t.Fatalf("local identity: %v", err)
		}
	}
	ctl, err := newAuthController(authConfig{
		Mode: mode, Store: st, TenantID: tenant, SecretKey: env.secret,
		SessionTTL: time.Hour, LocalAdmin: localAdmin,
	}, discardLogger())
	if err != nil {
		t.Fatalf("auth controller: %v", err)
	}
	env.ctrl = ctl
	mux := http.NewServeMux()
	ctl.register(mux)
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeAuthJSON(w, http.StatusOK, map[string]any{
			"tenantId":  r.Header.Get("X-Tenant-ID"),
			"accountId": r.Header.Get("X-Account-ID"),
			"botId":     r.Header.Get("X-Bot-ID"),
		})
	})
	mux.HandleFunc("GET /v1/auth/whoami", func(w http.ResponseWriter, r *http.Request) {
		writeAuthJSON(w, http.StatusOK, map[string]any{
			"tenantId":  r.Header.Get("X-Tenant-ID"),
			"accountId": r.Header.Get("X-Account-ID"),
			"botId":     r.Header.Get("X-Bot-ID"),
		})
	})
	env.handler = ctl.wrap(mux)
	env.server = httptest.NewServer(env.handler)
	t.Cleanup(env.server.Close)
	env.client = env.server.Client()
	return env
}

// do sends one request with an explicit Host and transport peer. A real
// httptest.Server always has a loopback peer, so the forged cases call the
// handler directly through doRaw.
func (e *localSessionEnv) do(method, path string, body any, bearer string) (int, map[string]any) {
	e.t.Helper()
	return e.doRaw(method, path, body, bearer, "127.0.0.1:13750", "127.0.0.1:41000", nil)
}

func (e *localSessionEnv) doRaw(method, path string, body any, bearer, host, remote string, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "http://"+host+path, reader)
	req.Host = host
	req.RemoteAddr = remote
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	var decoded map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	return rec.Code, decoded
}

// restartController rebuilds the controller over the same store (a process
// restart) so persistence of the local entry switch is exercised for real.
func (e *localSessionEnv) restartController() {
	e.t.Helper()
	admin, err := ensureLocalIdentity(context.Background(), e.st, e.tenant, discardLogger())
	if err != nil {
		e.t.Fatalf("local identity: %v", err)
	}
	ctl, err := newAuthController(authConfig{
		Mode: authModeLocalOnly, Store: e.st, TenantID: e.tenant, SecretKey: e.secret,
		SessionTTL: time.Hour, LocalAdmin: admin,
	}, discardLogger())
	if err != nil {
		e.t.Fatalf("auth controller: %v", err)
	}
	mux := http.NewServeMux()
	ctl.register(mux)
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeAuthJSON(w, http.StatusOK, map[string]any{"accountId": r.Header.Get("X-Account-ID")})
	})
	e.ctrl = ctl
	e.handler = ctl.wrap(mux)
}

func TestLocalAdminSessionE2E(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)

	// Fresh install: the session document names the local administrator and
	// offers the explicit entry; no credential form is needed.
	status, session := env.do(http.MethodGet, "/v1/auth/session", nil, "")
	if status != http.StatusOK || session["authenticated"] != true ||
		session["localAdmin"] != true || session["mode"] != "local-only" {
		t.Fatalf("fresh local session: %d %v", status, session)
	}
	if session["localEntryAvailable"] != true {
		t.Fatalf("fresh local session lacks localEntryAvailable: %v", session)
	}
	if _, minted := session["sessionId"]; minted {
		t.Fatalf("anonymous session document must not carry a session id: %v", session)
	}

	// The explicit bootstrap mints a real session.
	status, claimed := env.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	if status != http.StatusOK || claimed["authenticated"] != true || claimed["localAdmin"] != true {
		t.Fatalf("local session bootstrap: %d %v", status, claimed)
	}
	token, _ := claimed["token"].(string)
	sessionID, _ := claimed["sessionId"].(string)
	if token == "" || sessionID == "" {
		t.Fatalf("local session lacks token/sessionId: %v", claimed)
	}
	if claimed["expiresAt"] == nil {
		t.Fatalf("local session lacks expiresAt: %v", claimed)
	}

	// The bearer authenticates as the local administrator.
	status, sessions := env.do(http.MethodGet, "/v1/sessions", nil, token)
	if status != http.StatusOK || sessions["accountId"] != localAdminIDString {
		t.Fatalf("local session request: %d %v", status, sessions)
	}
	status, who := env.do(http.MethodGet, "/v1/auth/whoami", nil, token)
	if status != http.StatusOK || who["accountId"] != localAdminIDString {
		t.Fatalf("local session whoami: %d %v", status, who)
	}

	// An explicit logout ends the local entry: the next anonymous request is
	// 401 and the session document goes anonymous with the explicit entry.
	status, body := env.do(http.MethodPost, "/v1/auth/logout", nil, token)
	if status != http.StatusOK || body["authenticated"] != false {
		t.Fatalf("local logout: %d %v", status, body)
	}
	status, _ = env.do(http.MethodGet, "/v1/sessions", nil, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("anonymous request after logout = %d, want 401", status)
	}
	status, session = env.do(http.MethodGet, "/v1/auth/session", nil, "")
	if status != http.StatusOK || session["authenticated"] != false || session["localEntryAvailable"] != true {
		t.Fatalf("session after logout: %d %v", status, session)
	}
	// The revoked token does not authenticate either.
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, token); status != http.StatusUnauthorized {
		t.Fatalf("revoked local token = %d, want 401", status)
	}

	// A process restart keeps the explicit switch (the durable fact is the
	// newest local.session.* row, not memory).
	env.restartController()
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous request after restart = %d, want 401", status)
	}

	// The explicit local-session bootstrap restores the entry.
	status, again := env.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	if status != http.StatusOK || again["localAdmin"] != true {
		t.Fatalf("explicit re-entry: %d %v", status, again)
	}
	restored, _ := again["token"].(string)
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, restored); status != http.StatusOK {
		t.Fatalf("restored local session = %d, want 200", status)
	}

	// The ledger records both transitions under the local admin account.
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant, store.AuthEventFilter{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	var claimedSeen, optedOutSeen bool
	for _, event := range events {
		if event.AccountID == nil || event.AccountID.String() != localAdminIDString {
			continue
		}
		switch event.Kind {
		case store.AuthEventLocalSessionClaimed:
			claimedSeen = true
		case store.AuthEventLocalSessionOptOut:
			optedOutSeen = true
			if event.Detail["reason"] != "logout" {
				t.Fatalf("opt-out detail = %v, want reason=logout", event.Detail)
			}
		}
	}
	if !claimedSeen || !optedOutSeen {
		t.Fatalf("audit lacks local session facts: claimed=%v opted_out=%v", claimedSeen, optedOutSeen)
	}
}

func TestLocalAdminPasswordLoginSwitchE2E(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	hash, err := auth.HashPassword("correct-password-123")
	if err != nil {
		t.Fatal(err)
	}
	human, err := env.st.CreateAccount(context.Background(), store.AccountRecord{
		TenantID: env.tenant, ID: uuid.New(), Username: "operator", DisplayName: "Operator",
		Kind: "human", PasswordHash: hash, IsSuperAdmin: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Local administrator first.
	if status, body := env.do(http.MethodPost, "/v1/auth/local-session", nil, ""); status != http.StatusOK {
		t.Fatalf("local session: %d %v", status, body)
	}

	// A password login switches and sticks.
	status, login := env.do(http.MethodPost, "/v1/auth/login",
		map[string]any{"username": "operator", "password": "correct-password-123"}, "")
	if status != http.StatusOK || login["authenticated"] != true || login["token"] == nil {
		t.Fatalf("password login on local deployment: %d %v", status, login)
	}
	humanToken, _ := login["token"].(string)
	if login["localAdmin"] != nil {
		t.Fatalf("password login must not claim localAdmin: %v", login)
	}

	// Anonymous loopback no longer maps to the local admin.
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous after password switch = %d, want 401", status)
	}
	// The human session is the identity, and the session document still knows
	// that the local entry is available explicitly.
	status, session := env.do(http.MethodGet, "/v1/auth/session", nil, humanToken)
	if status != http.StatusOK || session["authenticated"] != true || session["localAdmin"] != nil {
		t.Fatalf("human session document: %d %v", status, session)
	}
	account, _ := session["account"].(map[string]any)
	if account["id"] != human.ID.String() || session["localEntryAvailable"] != true {
		t.Fatalf("human session identity = %v", session)
	}
	// A reload without a bearer stays at the gate, not at the local admin.
	status, session = env.do(http.MethodGet, "/v1/auth/session", nil, "")
	if status != http.StatusOK || session["authenticated"] != false {
		t.Fatalf("reload after switch: %d %v", status, session)
	}

	// A restart keeps it too.
	env.restartController()
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous after restart = %d, want 401", status)
	}

	// The explicit switch back ends the password session.
	status, local := env.do(http.MethodPost, "/v1/auth/local-session", nil, humanToken)
	if status != http.StatusOK || local["localAdmin"] != true {
		t.Fatalf("switch back to local admin: %d %v", status, local)
	}
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, humanToken); status != http.StatusUnauthorized {
		t.Fatalf("password session after switch back = %d, want 401", status)
	}
}

func TestLocalAdminSessionRemoteRejected(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	status, claimed := env.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	token, _ := claimed["token"].(string)
	if status != http.StatusOK || token == "" {
		t.Fatalf("local session: %d %v", status, claimed)
	}

	cases := []struct {
		name    string
		host    string
		remote  string
		headers map[string]string
	}{
		{
			name: "remote peer with loopback Host and the local bearer",
			host: "127.0.0.1:13750", remote: "203.0.113.7:41000",
			headers: map[string]string{"Authorization": "Bearer " + token},
		},
		{
			name: "loopback peer with a forged Host and the local bearer",
			host: "keel.example.com", remote: "127.0.0.1:41000",
			headers: map[string]string{"Authorization": "Bearer " + token},
		},
		{
			name: "remote peer with a forged plugin cookie",
			host: "127.0.0.1:13750", remote: "203.0.113.7:41000",
			headers: map[string]string{"Cookie": auth.PluginSessionCookieName + "=v1.AAAA.BBBB"},
		},
		{
			name: "remote peer with forged identity headers",
			host: "127.0.0.1:13750", remote: "203.0.113.7:41000",
			headers: map[string]string{
				"X-Account-ID":    localAdminIDString,
				"X-Tenant-ID":     env.tenant.String(),
				"X-Forwarded-For": "127.0.0.1",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := env.doRaw(http.MethodGet, "/v1/sessions", nil, "", tc.host, tc.remote, tc.headers)
			if status != http.StatusForbidden || body["code"] != "loopback_only" {
				t.Fatalf("remote request = %d %v, want 403 loopback_only", status, body)
			}
			// The bootstrap route is refused the same way.
			status, body = env.doRaw(http.MethodPost, "/v1/auth/local-session", nil, "", tc.host, tc.remote, tc.headers)
			if status != http.StatusForbidden || body["code"] != "loopback_only" {
				t.Fatalf("remote local-session = %d %v, want 403 loopback_only", status, body)
			}
		})
	}
}

func TestLocalAdminSessionRequiredMode(t *testing.T) {
	// Mint a local session on a local-only controller over a store, then prove
	// a required-mode controller on the same store/tenant/secret refuses it.
	local := newLocalSessionEnv(t, authModeLocalOnly)
	status, claimed := local.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	token, _ := claimed["token"].(string)
	if status != http.StatusOK || token == "" {
		t.Fatalf("local session: %d %v", status, claimed)
	}

	required := &localSessionEnv{t: t, st: local.st, tenant: local.tenant, secret: testSecretKey()}
	ctl, err := newAuthController(authConfig{
		Mode: authModeRequired, Store: local.st, TenantID: local.tenant, SecretKey: required.secret,
		SessionTTL: time.Hour,
	}, discardLogger())
	if err != nil {
		t.Fatalf("required controller: %v", err)
	}
	mux := http.NewServeMux()
	ctl.register(mux)
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeAuthJSON(w, http.StatusOK, map[string]any{"accountId": r.Header.Get("X-Account-ID")})
	})
	required.handler = ctl.wrap(mux)
	required.ctrl = ctl

	// No local administrator to mint: the route answers a typed 409.
	status, body := required.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	if status != http.StatusConflict || body["code"] != "local_session_unavailable" {
		t.Fatalf("required local-session = %d %v, want 409 local_session_unavailable", status, body)
	}
	// The local session token is not a credential in required mode.
	if status, body := required.do(http.MethodGet, "/v1/sessions", nil, token); status != http.StatusUnauthorized {
		t.Fatalf("local token on required = %d %v, want 401", status, body)
	}
	// The session document never advertises a local entry.
	status, session := required.do(http.MethodGet, "/v1/auth/session", nil, "")
	if status != http.StatusOK || session["authenticated"] != false {
		t.Fatalf("required session document: %d %v", status, session)
	}
	if _, offered := session["localEntryAvailable"]; offered {
		t.Fatalf("required session document advertises a local entry: %v", session)
	}
}

func TestLocalAdminSessionBotKeyIsNotLocalAdmin(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	status, body := env.do(http.MethodGet, "/v1/sessions", nil, "keel_bot_unknown-key")
	if status != http.StatusUnauthorized || body["code"] != "invalid_api_key" {
		t.Fatalf("bot key in local mode = %d %v, want 401 invalid_api_key", status, body)
	}
	// A machine credential never inherits the local admin even when it is the
	// only credential present.
	status, body = env.do(http.MethodGet, "/v1/auth/whoami", nil, "keel_bot_unknown-key")
	if status != http.StatusUnauthorized || body["code"] != "invalid_api_key" {
		t.Fatalf("bot key whoami = %d %v, want 401 invalid_api_key", status, body)
	}
}
