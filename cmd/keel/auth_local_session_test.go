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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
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
	// The local-session route requires its CSRF preflight header; sending it on
	// every request keeps the positive flows on the same path the web client
	// uses. The guard's negative cases call doRaw directly.
	return e.doRaw(method, path, body, bearer, "127.0.0.1:13750", "127.0.0.1:41000",
		map[string]string{"X-Keel-Local-Session": "1"})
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
	// The reported expiry is the configured local-session lifetime (30 days),
	// not the 12h human SessionTTL; the auth_sessions row uses the same value.
	expiresText, _ := claimed["expiresAt"].(string)
	expiresAt, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil {
		t.Fatalf("expiresAt %q: %v", expiresText, err)
	}
	if remaining := time.Until(expiresAt); remaining < 29*24*time.Hour || remaining > 31*24*time.Hour {
		t.Fatalf("local session expires in %v, want ~30d", remaining)
	}
	mintedRow, err := env.st.GetAuthSession(context.Background(), env.tenant, uuid.MustParse(sessionID))
	if err != nil {
		t.Fatalf("read minted local session: %v", err)
	}
	if delta := mintedRow.ExpiresAt.Sub(expiresAt); delta > time.Minute || delta < -time.Minute {
		t.Fatalf("reported expiry %v differs from the row %v", expiresAt, mintedRow.ExpiresAt)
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

func TestLocalAdminSessionCSRFGuard(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	cases := []struct {
		name    string
		headers map[string]string
		status  int
		code    string
	}{
		{
			name: "missing preflight header",
			// A cross-site simple POST cannot set a custom header.
			headers: nil, status: http.StatusForbidden, code: "local_session_preflight_required",
		},
		{
			name: "cross-site origin",
			headers: map[string]string{
				"X-Keel-Local-Session": "1",
				"Origin":               "https://evil.example",
			},
			status: http.StatusForbidden, code: "local_session_preflight_required",
		},
		{
			name: "cross-site fetch metadata",
			headers: map[string]string{
				"X-Keel-Local-Session": "1",
				"Sec-Fetch-Site":       "cross-site",
				"Origin":               "https://evil.example",
			},
			status: http.StatusForbidden, code: "local_session_preflight_required",
		},
		{
			name: "same-origin request with the preflight header",
			headers: map[string]string{
				"X-Keel-Local-Session": "1",
				"Origin":               "http://127.0.0.1:13750",
				"Sec-Fetch-Site":       "same-origin",
			},
			status: http.StatusOK,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := env.doRaw(http.MethodPost, "/v1/auth/local-session", nil, "",
				"127.0.0.1:13750", "127.0.0.1:41000", tc.headers)
			if status != tc.status {
				t.Fatalf("local-session = %d %v, want %d", status, body, tc.status)
			}
			if tc.code != "" && body["code"] != tc.code {
				t.Fatalf("local-session code = %v, want %s", body["code"], tc.code)
			}
			if status == http.StatusOK {
				token, _ := body["token"].(string)
				if body["localAdmin"] != true || token == "" {
					t.Fatalf("same-origin local session: %v", body)
				}
				// Leave the next case a fresh gate.
				if status, _ := env.do(http.MethodPost, "/v1/auth/logout", nil, token); status != http.StatusOK {
					t.Fatalf("logout after local session = %d", status)
				}
			}
		})
	}
}

// raceLocalSession starts POST /v1/auth/local-session, pauses it after the
// session row is minted and before the entry claim, runs exit, then releases
// the claim. It returns the minted session id and the local-session response.
func raceLocalSession(t *testing.T, env *localSessionEnv, exit func(*localSessionEnv) (int, map[string]any)) (uuid.UUID, int, map[string]any) {
	t.Helper()
	minted := make(chan uuid.UUID, 1)
	release := make(chan struct{})
	env.ctrl.localSessionTestHook = func(id uuid.UUID) {
		minted <- id
		<-release
	}
	type answer struct {
		status int
		body   map[string]any
	}
	done := make(chan answer, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:13750/v1/auth/local-session", nil)
		req.Host = "127.0.0.1:13750"
		req.RemoteAddr = "127.0.0.1:41000"
		req.Header.Set("X-Keel-Local-Session", "1")
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		done <- answer{status: rec.Code, body: body}
	}()
	sessionID := <-minted
	exitStatus, exitBody := exit(env)
	close(release)
	result := <-done
	if exitStatus != http.StatusOK {
		t.Fatalf("exit during an in-flight local session = %d %v", exitStatus, exitBody)
	}
	return sessionID, result.status, result.body
}

func TestLocalAdminClaimOptOutRace(t *testing.T) {
	ctx := context.Background()

	t.Run("logout wins the race", func(t *testing.T) {
		env := newLocalSessionEnv(t, authModeLocalOnly)
		sessionID, status, body := raceLocalSession(t, env, func(env *localSessionEnv) (int, map[string]any) {
			return env.do(http.MethodPost, "/v1/auth/logout", nil, "")
		})
		if status != http.StatusConflict || body["code"] != "local_session_superseded" {
			t.Fatalf("in-flight local session = %d %v, want 409 local_session_superseded", status, body)
		}
		// The row minted before the opt-out must not authenticate: the opt-out
		// revokes it, and the failed claim revokes again.
		session, err := env.st.GetAuthSession(ctx, env.tenant, sessionID)
		if err != nil {
			t.Fatalf("read minted session: %v", err)
		}
		if session.Active(time.Now()) {
			t.Fatalf("minted local session survived logout: %+v", session)
		}
		// The durable switch stays opted out (the failed claim wrote no later
		// local.session.claimed row).
		if enabled, err := loadLocalEntryState(ctx, env.st, env.tenant); err != nil || enabled {
			t.Fatalf("durable local entry = %v, err=%v; want opted out", enabled, err)
		}
		if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
			t.Fatalf("anonymous after race = %d, want 401", status)
		}
		env.restartController()
		if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
			t.Fatalf("anonymous after race+restart = %d, want 401", status)
		}
	})

	t.Run("password login wins the race", func(t *testing.T) {
		env := newLocalSessionEnv(t, authModeLocalOnly)
		hash, err := auth.HashPassword("correct-password-123")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := env.st.CreateAccount(ctx, store.AccountRecord{
			TenantID: env.tenant, ID: uuid.New(), Username: "operator", DisplayName: "Operator",
			Kind: "human", PasswordHash: hash,
		}); err != nil {
			t.Fatal(err)
		}
		loginToken := ""
		sessionID, status, body := raceLocalSession(t, env, func(env *localSessionEnv) (int, map[string]any) {
			status, login := env.do(http.MethodPost, "/v1/auth/login",
				map[string]any{"username": "operator", "password": "correct-password-123"}, "")
			loginToken, _ = login["token"].(string)
			return status, login
		})
		if status != http.StatusConflict || body["code"] != "local_session_superseded" {
			t.Fatalf("in-flight local session = %d %v, want 409 local_session_superseded", status, body)
		}
		session, err := env.st.GetAuthSession(ctx, env.tenant, sessionID)
		if err != nil {
			t.Fatalf("read minted session: %v", err)
		}
		if session.Active(time.Now()) {
			t.Fatalf("minted local session survived the password switch: %+v", session)
		}
		if enabled, err := loadLocalEntryState(ctx, env.st, env.tenant); err != nil || enabled {
			t.Fatalf("durable local entry = %v, err=%v; want opted out", enabled, err)
		}
		if loginToken == "" {
			t.Fatal("password login returned no token")
		}
		if status, sessions := env.do(http.MethodGet, "/v1/sessions", nil, loginToken); status != http.StatusOK {
			t.Fatalf("password session after race = %d %v, want 200", status, sessions)
		}
		if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
			t.Fatalf("anonymous after password-switch race = %d, want 401", status)
		}
		// A restart keeps the switched state too (the ledger, not memory).
		env.restartController()
		if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
			t.Fatalf("anonymous after password-switch race+restart = %d, want 401", status)
		}
	})
}

// TestLocalAdminLogoutRevokeFailure pins the honesty rule for a partial
// logout: the opt-out fact is durable, but if the account-wide revocation
// fails, the handler answers 500 instead of claiming success while another
// local-admin token is still live. A later successful logout finishes it.
func TestLocalAdminLogoutRevokeFailure(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	if status, body := env.do(http.MethodPost, "/v1/auth/local-session", nil, ""); status != http.StatusOK {
		t.Fatalf("first local session: %d %v", status, body)
	}
	status, second := env.do(http.MethodPost, "/v1/auth/local-session", nil, "")
	if status != http.StatusOK {
		t.Fatalf("second local session: %d %v", status, second)
	}
	secondToken, _ := second["token"].(string)
	if secondToken == "" {
		t.Fatalf("second local session lacks a token: %v", second)
	}

	env.ctrl.localRevokeTestHook = func(context.Context) error {
		return errors.New("revocation unavailable")
	}
	// Log out anonymously: the entry is disabled by the durable fact, but the
	// account-wide revocation fails.
	status, body := env.do(http.MethodPost, "/v1/auth/logout", nil, "")
	if status != http.StatusInternalServerError || body["code"] != "local_opt_out_failed" {
		t.Fatalf("logout with failed revoke = %d %v, want 500 local_opt_out_failed", status, body)
	}
	// The failure is real: the other browser's token is still live.
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, secondToken); status != http.StatusOK {
		t.Fatalf("held local token after failed revoke = %d, want 200", status)
	}
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous after failed revoke = %d, want 401 (the opt-out fact is durable)", status)
	}

	// Once revocation works, a retry ends the held session.
	env.ctrl.localRevokeTestHook = nil
	status, body = env.do(http.MethodPost, "/v1/auth/logout", nil, "")
	if status != http.StatusOK {
		t.Fatalf("logout retry = %d %v, want 200", status, body)
	}
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, secondToken); status != http.StatusUnauthorized {
		t.Fatalf("held local token after revoke retry = %d, want 401", status)
	}
}

// TestLocalAdminSupersededClaimKeepsReentry pins the blast radius of a losing
// claim: it revokes only the row it minted, not a legitimate re-entry that
// landed after the logout.
func TestLocalAdminSupersededClaimKeepsReentry(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	var hookMu sync.Mutex
	hookCalls := 0
	firstMinted := make(chan uuid.UUID, 1)
	releaseFirst := make(chan struct{})
	env.ctrl.localSessionTestHook = func(id uuid.UUID) {
		hookMu.Lock()
		call := hookCalls
		hookCalls++
		hookMu.Unlock()
		if call == 0 {
			firstMinted <- id
			<-releaseFirst
		}
	}
	type answer struct {
		status int
		body   map[string]any
	}
	postLocal := func() <-chan answer {
		done := make(chan answer, 1)
		go func() {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:13750/v1/auth/local-session", nil)
			req.Host = "127.0.0.1:13750"
			req.RemoteAddr = "127.0.0.1:41000"
			req.Header.Set("X-Keel-Local-Session", "1")
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, req)
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			done <- answer{status: rec.Code, body: body}
		}()
		return done
	}

	firstDone := postLocal()
	firstID := <-firstMinted
	// The exit lands while the first request sits between mint and claim.
	if status, body := env.do(http.MethodPost, "/v1/auth/logout", nil, ""); status != http.StatusOK {
		t.Fatalf("logout during in-flight claim = %d %v", status, body)
	}
	// A second, explicit re-entry claims normally after the logout.
	secondDone := postLocal()
	second := <-secondDone
	if second.status != http.StatusOK || second.body["localAdmin"] != true {
		t.Fatalf("explicit re-entry = %d %v", second.status, second.body)
	}
	secondToken, _ := second.body["token"].(string)
	if secondToken == "" {
		t.Fatalf("explicit re-entry lacks a token: %v", second.body)
	}

	// The stale claim loses and must not revoke the re-entry's session.
	close(releaseFirst)
	first := <-firstDone
	if first.status != http.StatusConflict || first.body["code"] != "local_session_superseded" {
		t.Fatalf("superseded claim = %d %v, want 409 local_session_superseded", first.status, first.body)
	}
	firstRow, err := env.st.GetAuthSession(context.Background(), env.tenant, firstID)
	if err != nil {
		t.Fatalf("read superseded session: %v", err)
	}
	if firstRow.Active(time.Now()) {
		t.Fatalf("superseded session survived: %+v", firstRow)
	}
	if status, _ := env.do(http.MethodGet, "/v1/sessions", nil, secondToken); status != http.StatusOK {
		t.Fatalf("re-entry token after superseded claim = %d, want 200", status)
	}
	if enabled, err := loadLocalEntryState(context.Background(), env.st, env.tenant); err != nil || !enabled {
		t.Fatalf("durable local entry = %v, err=%v; want enabled by the re-entry", enabled, err)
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

	// The same holds for a valid bot key: it is a real machine identity, but
	// never the local administrator and never a browser session.
	ctx := context.Background()
	botAccount, err := env.ctrl.service.CreateAccount(ctx, env.ctrl.cfg.LocalAdmin, auth.AccountInput{
		Username: "local-bot", DisplayName: "Local Bot", Kind: "bot",
	})
	if err != nil {
		t.Fatalf("create bot account: %v", err)
	}
	role, err := env.st.CreateRole(ctx, store.RoleRecord{
		TenantID: env.tenant, ID: uuid.New(), Name: "Local Bot",
	})
	if err != nil {
		t.Fatalf("create bot role: %v", err)
	}
	profile, err := env.st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: env.tenant, ID: uuid.New(), AccountID: botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create bot profile: %v", err)
	}
	if _, err := env.st.CreateBot(ctx, store.BotRecord{
		TenantID: env.tenant, ID: "local-bot", Name: "Local Bot", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{"tools":[],"context":{"permissions":[]}}`),
	}); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	minted, err := auth.MintBotKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.CreateBotAPIKey(ctx, env.tenant, uuid.New(), minted.Hash,
		minted.Prefix, botAccount.ID, "local-bot", "local-mode"); err != nil {
		t.Fatalf("mint bot key: %v", err)
	}
	status, body = env.do(http.MethodGet, "/v1/auth/session", nil, minted.Plaintext)
	if status != http.StatusForbidden || body["code"] != "machine_browser_forbidden" {
		t.Fatalf("valid bot key on the browser auth surface = %d %v, want 403 machine_browser_forbidden", status, body)
	}
	status, body = env.do(http.MethodGet, "/v1/sessions", nil, minted.Plaintext)
	if status != http.StatusOK || body["accountId"] != botAccount.ID.String() {
		t.Fatalf("valid bot key identity = %d %v, want account %s", status, body, botAccount.ID)
	}
	if body["accountId"] == localAdminIDString {
		t.Fatalf("valid bot key inherited the local administrator: %v", body)
	}
}

// TestLocalAdminIdentityHeadersCannotChooseIdentity pins the native shell's
// security boundary (issue #189): the identity is the server's local-admin
// principal, and a forged X-Account-ID / X-Tenant-ID / X-Bot-ID (or a user
// header such as X-Forwarded-User) cannot select another account. A forged
// session bearer is rejected instead of falling back to the local admin.
func TestLocalAdminIdentityHeadersCannotChooseIdentity(t *testing.T) {
	env := newLocalSessionEnv(t, authModeLocalOnly)
	forged := map[string]string{
		"X-Tenant-ID":          uuid.New().String(),
		"X-Account-ID":         uuid.New().String(),
		"X-Bot-ID":             "forged-bot",
		"X-Forwarded-User":     "root",
		"X-Keel-Local-Session": "1",
	}

	status, body := env.doRaw(http.MethodGet, "/v1/auth/whoami", nil, "",
		"127.0.0.1:13750", "127.0.0.1:41000", forged)
	if status != http.StatusOK {
		t.Fatalf("anonymous local whoami = %d %v", status, body)
	}
	if body["accountId"] != localAdminIDString || body["tenantId"] != env.tenant.String() || body["botId"] != "" {
		t.Fatalf("forged identity headers reached the handler: %v", body)
	}

	// The claim path is the native shell's entry. Its session document must
	// name the built-in local admin, never the headers' account.
	status, claimed := env.doRaw(http.MethodPost, "/v1/auth/local-session", nil, "",
		"127.0.0.1:13750", "127.0.0.1:41000", forged)
	if status != http.StatusOK || claimed["localAdmin"] != true {
		t.Fatalf("local session with forged headers = %d %v", status, claimed)
	}
	account, _ := claimed["account"].(map[string]any)
	if account["id"] != localAdminIDString || account["username"] != localAdminUsername {
		t.Fatalf("local session identity = %v, want %s", account, localAdminIDString)
	}

	// A bearer that looks like a session token but does not verify is a 401,
	// not a silent fallback to the local administrator.
	status, body = env.doRaw(http.MethodGet, "/v1/auth/whoami", nil, "keel_sess_v1.invalid.invalid",
		"127.0.0.1:13750", "127.0.0.1:41000", forged)
	if status != http.StatusUnauthorized {
		t.Fatalf("invalid bearer = %d %v, want 401", status, body)
	}
	if body["accountId"] == localAdminIDString {
		t.Fatalf("invalid bearer inherited the local administrator: %v", body)
	}
}

// TestRequiredAuthRejectsForgedIdentityHeaders keeps the remote/Web deployment
// unchanged (issue #189): auth=required has no local entry, and forged identity
// headers grant nothing.
func TestRequiredAuthRejectsForgedIdentityHeaders(t *testing.T) {
	env := newLocalSessionEnv(t, authModeRequired)
	// Bootstrap a real super admin so the deployment has accounts: the
	// anonymous answer must be 401, not the no-admin 503.
	setup, hash, err := auth.MintSetupToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.CreateBootstrapToken(context.Background(), env.tenant, hash,
		time.Now().UTC().Add(time.Hour), "local-session-test"); err != nil {
		t.Fatalf("create bootstrap token: %v", err)
	}
	if _, err := env.ctrl.service.Bootstrap(context.Background(), setup, "root", "root-password-123", "Root"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	forged := map[string]string{
		"X-Tenant-ID":          uuid.New().String(),
		"X-Account-ID":         uuid.New().String(),
		"X-Bot-ID":             "forged-bot",
		"X-Keel-Local-Session": "1",
	}

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/auth/whoami"},
		{http.MethodGet, "/v1/sessions"},
	} {
		status, body := env.doRaw(tc.method, tc.path, nil, "",
			"127.0.0.1:13750", "127.0.0.1:41000", forged)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s %s anonymous + forged headers = %d %v, want 401", tc.method, tc.path, status, body)
		}
	}

	status, body := env.doRaw(http.MethodPost, "/v1/auth/local-session", nil, "",
		"127.0.0.1:13750", "127.0.0.1:41000", forged)
	if status != http.StatusConflict || body["code"] != "local_session_unavailable" {
		t.Fatalf("required local-session = %d %v, want 409 local_session_unavailable", status, body)
	}

	status, body = env.doRaw(http.MethodGet, "/v1/auth/whoami", nil, "keel_sess_v1.invalid.invalid",
		"127.0.0.1:13750", "127.0.0.1:41000", forged)
	if status != http.StatusUnauthorized {
		t.Fatalf("required forged bearer = %d %v, want 401", status, body)
	}
}
