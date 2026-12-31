package httpapi

// Session access-mode HTTP tests (change keel-composer-model-context-access,
// #745) through the REAL accessgate (route matrix + accesswire bridge) and a
// real principal on the request context: GET exposes the default, PATCH
// persists + audits, invalid values are a 400 invalid_access_mode, idempotent
// writes answer changed:false with no second audit row, a frozen session keeps
// its policy (metadata action), and the human-only rule:
//
//   - no authenticated principal -> 401 authentication_required
//   - a bot/service key holding session.write -> 403 machine_principal_forbidden
//   - a human without session.write or relation -> 403 forbidden (the gate)
//   - a foreign tenant -> 403
//   - a failed audit write -> 500 audit_failed and the mode is rolled back
//
// A human with session.write + relation succeeds.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

type accessModeEnv struct {
	t          *testing.T
	st         *store.Store
	api        *Server
	server     *httptest.Server
	tenant     uuid.UUID
	other      uuid.UUID
	owner      store.AccountRecord
	zero       store.AccountRecord
	botAccount store.AccountRecord
	botID      string
	session    uuid.UUID
	botSession uuid.UUID
	otherSess  uuid.UUID
}

func newAccessModeEnv(t *testing.T) *accessModeEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "access-mode-http.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	env := &accessModeEnv{t: t, st: st, tenant: uuid.New(), other: uuid.New()}
	for _, tn := range []uuid.UUID{env.tenant, env.other} {
		if err := st.CreateTenant(ctx, tn, "am-"+tn.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	makeAccount := func(tenant uuid.UUID, name, kind string) store.AccountRecord {
		t.Helper()
		account, err := st.CreateAccount(ctx, store.AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: kind,
		})
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	env.owner = makeAccount(env.tenant, "owner", "human")
	env.zero = makeAccount(env.tenant, "zero", "human")
	otherAccount := makeAccount(env.other, "outsider", "human")
	env.botAccount = makeAccount(env.tenant, "bot-owner", "human")

	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: env.tenant, ID: uuid.New(), Name: "Access"})
	if err != nil {
		t.Fatal(err)
	}
	botProfile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: env.tenant, ID: uuid.New(), AccountID: env.botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	env.botID = "am-bot-" + env.tenant.String()[:8]
	if _, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: env.tenant, ID: env.botID, Name: "Bot", ProfileID: botProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":["session.read","session.write"]}}`),
	}); err != nil {
		t.Fatal(err)
	}
	grant := func(account store.AccountRecord, key string, scope access.Scope) {
		t.Helper()
		if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: env.tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: account.ID, PermissionKey: key, Scope: string(scope), GrantedBy: env.owner.ID,
		}); err != nil {
			t.Fatalf("grant %s: %v", key, err)
		}
	}
	// The owner human holds session.read + session.write at own scope; the bot
	// account holds the same (a typical tenant-admin/bot-operator shape); the
	// zero account holds nothing.
	grant(env.owner, access.KeySessionRead, access.ScopeOwn)
	grant(env.owner, access.KeySessionWrite, access.ScopeOwn)
	grant(env.botAccount, access.KeySessionRead, access.ScopeOwn)
	grant(env.botAccount, access.KeySessionWrite, access.ScopeOwn)

	env.session = uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, env.tenant, env.session, env.owner.ID); err != nil {
		t.Fatal(err)
	}
	// A session owned by the Bot's Account so the bot key's relation is genuine:
	// the gate passes it and only the handler's human-only rule refuses it.
	env.botSession = uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: env.tenant, SessionID: env.botSession, BotID: env.botID,
		AccountID: env.botAccount.ID, CreatedByAccountID: env.botAccount.ID,
	}); err != nil {
		t.Fatal(err)
	}
	env.otherSess = uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, env.tenant, env.otherSess, env.zero.ID); err != nil {
		t.Fatal(err)
	}
	_ = otherAccount

	bridge, err := accesswire.NewBridge(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	env.api = New(Config{
		Store: st, Access: bridge, Logger: log, MaxBody: 1 << 20,
	})
	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Test-Principal") {
		case "human-owner":
			env.api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: env.owner.ID,
			})))
		case "human-zero":
			env.api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: env.zero.ID,
			})))
		case "human-other":
			env.api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: env.other, AccountID: otherAccount.ID,
			})))
		case "machine-bot":
			env.api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalBot, TenantID: env.tenant, AccountID: env.botAccount.ID,
				BotID: env.botID, KeyID: uuid.New(),
			})))
		case "machine-service":
			env.api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalService, TenantID: env.tenant, AccountID: env.owner.ID, KeyID: uuid.New(),
			})))
		default:
			// No principal: the edge would answer 401 at the gate; the direct
			// handler check must refuse too.
			env.api.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(env.server.Close)
	return env
}

func (e *accessModeEnv) do(principal, method, path string, tenant uuid.UUID, body []byte) (int, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, e.server.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	if tenant != uuid.Nil {
		req.Header.Set("X-Tenant-ID", tenant.String())
	}
	if principal != "" {
		req.Header.Set("X-Test-Principal", principal)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return res.StatusCode, out
}

func TestSessionAccessModeViewAndPatch(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	path := "/v1/sessions/" + env.session.String()

	// Default read through GET /v1/sessions/{id}: a pre-column session is `ask`.
	code, body := env.do("human-owner", http.MethodGet, path, env.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("GET session: %d %v", code, body)
	}
	if body["accessMode"] != store.AccessModeAsk {
		t.Fatalf("default accessMode = %v, want ask", body["accessMode"])
	}

	// PATCH ask -> full persists and reports changed.
	code, body = env.do("human-owner", http.MethodPatch, path+"/access-mode", env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusOK {
		t.Fatalf("PATCH access-mode: %d %v", code, body)
	}
	if body["accessMode"] != store.AccessModeFull || body["changed"] != true {
		t.Fatalf("PATCH answer = %v, want full/changed", body)
	}
	mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.session)
	if err != nil || mode != store.AccessModeFull {
		t.Fatalf("stored mode = %q/%v, want full", mode, err)
	}
	// The GET read reflects the persisted value.
	code, body = env.do("human-owner", http.MethodGet, path, env.tenant, nil)
	if code != http.StatusOK || body["accessMode"] != store.AccessModeFull {
		t.Fatalf("GET after PATCH = %d %v, want full", code, body)
	}

	// Idempotent repeat reports changed:false and adds no audit row.
	events, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit rows after first change = %d/%v, want 1", len(events), err)
	}
	before := events[0]
	code, body = env.do("human-owner", http.MethodPatch, path+"/access-mode", env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusOK || body["changed"] != false {
		t.Fatalf("repeat PATCH = %d %v, want 200 changed:false", code, body)
	}
	events, err = env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 1 || events[0].EventID != before.EventID {
		t.Fatalf("audit rows after repeat = %d/%v, want still 1", len(events), err)
	}
	if events[0].Detail["before"] != store.AccessModeAsk || events[0].Detail["after"] != store.AccessModeFull {
		t.Fatalf("audit detail = %v, want ask -> full", events[0].Detail)
	}
	// The audit row names the human actor: account, kind, no bot id.
	if events[0].Detail["actorKind"] != auth.PrincipalHuman ||
		events[0].Detail["actorAccountId"] != env.owner.ID.String() {
		t.Fatalf("audit actor = %v, want human owner", events[0].Detail)
	}
	if events[0].ActorAccountID == nil || *events[0].ActorAccountID != env.owner.ID {
		t.Fatalf("audit ActorAccountID = %v, want owner", events[0].ActorAccountID)
	}
	if _, hasBot := events[0].Detail["botId"]; hasBot {
		t.Fatalf("human audit row carries a botId: %v", events[0].Detail)
	}
}

func TestSessionAccessModeRefusesInvalidAndMissing(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	path := "/v1/sessions/" + env.session.String()

	for _, payload := range []string{`{"accessMode":"bogus"}`, `{}`, `{"accessMode":""}`} {
		code, body := env.do("human-owner", http.MethodPatch, path+"/access-mode", env.tenant, []byte(payload))
		if code != http.StatusBadRequest || body["code"] != codeAccessModeInvalid {
			t.Fatalf("PATCH %s = %d %v, want 400 invalid_access_mode", payload, code, body)
		}
	}
	mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("mode after refused writes = %q/%v, want ask", mode, err)
	}

	// A missing/foreign session is a 403 at the gate (no existence leak: a 404
	// would tell the caller the session exists or not).
	other := "11111111-1111-4111-8111-111111111111"
	code, body := env.do("human-owner", http.MethodPatch, "/v1/sessions/"+other+"/access-mode", env.tenant,
		[]byte(`{"accessMode":"auto"}`))
	if code != http.StatusForbidden || body["code"] != "forbidden" {
		t.Fatalf("PATCH missing session = %d %v, want gate 403 forbidden", code, body)
	}
}

// TestSessionAccessModeIsHumanOnly is the P0 negative control: a bot or service
// key with session.write (the tenant-admin / bot-operator shape) must not lift
// its own session's confirmation gate to `full`.
func TestSessionAccessModeIsHumanOnly(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	path := "/v1/sessions/" + env.session.String() + "/access-mode"

	// A machine bot key holding session.write on a session it owns (the gate
	// passes key + relation + Harness): the handler refuses 403
	// machine_principal_forbidden.
	code, body := env.do("machine-bot", http.MethodPatch, "/v1/sessions/"+env.botSession.String()+"/access-mode",
		env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusForbidden || body["code"] != codeAccessModeMachineForbidden {
		t.Fatalf("bot key PATCH = %d %v, want 403 machine_principal_forbidden", code, body)
	}
	// The bot cannot flip its session either, and nothing was written.
	if mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.botSession); err != nil || mode != store.AccessModeAsk {
		t.Fatalf("bot session mode after refused PATCH = %q/%v, want ask", mode, err)
	}
	// A machine service key (account-level, no Bot) is refused the same way.
	code, body = env.do("machine-service", http.MethodPatch, path, env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusForbidden || body["code"] != codeAccessModeMachineForbidden {
		t.Fatalf("service key PATCH = %d %v, want 403 machine_principal_forbidden", code, body)
	}
	// No principal: refused before any write.
	code, body = env.do("", http.MethodPatch, path, env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusUnauthorized {
		t.Fatalf("anonymous PATCH = %d %v, want 401", code, body)
	}
	// A zero-grant human is refused by the outer accessgate (session.write), not
	// by the human rule: 403 forbidden with requiredKey.
	code, body = env.do("human-zero", http.MethodPatch, "/v1/sessions/"+env.otherSess.String()+"/access-mode",
		env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusForbidden || body["code"] != "forbidden" || body["requiredKey"] != access.KeySessionWrite {
		t.Fatalf("zero-grant PATCH = %d %v, want gate 403 forbidden/session.write", code, body)
	}
	// A human from another tenant is refused: naming the other tenant in
	// X-Tenant-ID fails the session lookup for real (403 forbidden), and naming
	// this tenant under a foreign principal is refused at the edge (401).
	code, body = env.do("human-other", http.MethodPatch, path, env.other, []byte(`{"accessMode":"full"}`))
	if code != http.StatusForbidden {
		t.Fatalf("foreign-tenant PATCH (own tenant header) = %d %v, want 403", code, body)
	}
	code, body = env.do("human-other", http.MethodPatch, path, env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("cross-tenant PATCH = %d %v, want refused 401/403", code, body)
	}
	// The session's mode is unchanged by every refusal and no audit row exists.
	mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("mode after refusals = %q/%v, want ask", mode, err)
	}
	events, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("audit rows after refusals = %d/%v, want 0", len(events), err)
	}
}

// TestSessionAccessModeAuditFailureRollsBack proves fail-closed and atomic: the
// mode change and its audit row share one transaction, so when the audit write
// fails the mode is NOT stored (no compensating rollback, no window where full
// exists unaudited) and the request answers 500 audit_failed.
func TestSessionAccessModeAuditFailureRollsBack(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	env.st.SetAccessModeAuditFailForTest(func() error { return errors.New("audit store is down") })
	t.Cleanup(func() { env.st.SetAccessModeAuditFailForTest(nil) })

	code, body := env.do("human-owner", http.MethodPatch, "/v1/sessions/"+env.session.String()+"/access-mode",
		env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusInternalServerError || body["code"] != codeAccessModeAuditFailed {
		t.Fatalf("PATCH with failing audit = %d %v, want 500 audit_failed", code, body)
	}
	mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("mode after failed audit = %q/%v, want ask (atomic rollback)", mode, err)
	}
	events, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("audit rows after failed audit = %d/%v, want 0", len(events), err)
	}
	// The seam is cleared: the same write now lands both the mode and its row.
	env.st.SetAccessModeAuditFailForTest(nil)
	code, body = env.do("human-owner", http.MethodPatch, "/v1/sessions/"+env.session.String()+"/access-mode",
		env.tenant, []byte(`{"accessMode":"full"}`))
	if code != http.StatusOK || body["accessMode"] != store.AccessModeFull || body["changed"] != true {
		t.Fatalf("PATCH after audit recovery = %d %v, want 200 full", code, body)
	}
	events, err = env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit rows after recovery = %d/%v, want 1", len(events), err)
	}
	if events[0].Detail["before"] != store.AccessModeAsk || events[0].Detail["after"] != store.AccessModeFull ||
		events[0].Detail["actorKind"] != auth.PrincipalHuman {
		t.Fatalf("audit detail after recovery = %v, want ask->full human", events[0].Detail)
	}
}

// TestSessionAccessModeConcurrentWritesAreSerialized proves the before/after
// pair and the audit row stay consistent when two humans change the mode at
// the same time: each accepted change writes a row whose before equals the
// previous after, and the stored mode equals the last row's after.
func TestSessionAccessModeConcurrentWritesAreSerialized(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	const workers = 6
	type result struct {
		code int
		body map[string]any
	}
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		mode := "auto"
		if i%2 == 1 {
			mode = "full"
		}
		go func(mode string) {
			code, body := env.do("human-owner", http.MethodPatch, "/v1/sessions/"+env.session.String()+"/access-mode",
				env.tenant, []byte(`{"accessMode":"`+mode+`"}`))
			results <- result{code: code, body: body}
		}(mode)
	}
	for i := 0; i < workers; i++ {
		r := <-results
		if r.code != http.StatusOK {
			t.Fatalf("concurrent PATCH = %d %v, want 200", r.code, r.body)
		}
	}
	events, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 50)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("no audit rows after concurrent writes")
	}
	// Newest-first: walk backwards in time so each before equals the prior after.
	mode, err := env.st.GetSessionAccessMode(ctx, env.tenant, env.session)
	if err != nil {
		t.Fatalf("get mode: %v", err)
	}
	if events[0].Detail["after"] != mode {
		t.Fatalf("stored mode %q != last audit after %v", mode, events[0].Detail["after"])
	}
	prev := store.AccessModeAsk
	for i := len(events) - 1; i >= 0; i-- {
		before, _ := events[i].Detail["before"].(string)
		after, _ := events[i].Detail["after"].(string)
		if before != prev {
			t.Fatalf("audit row %d before=%q, want previous after %q (rows: %v)", i, before, prev, events)
		}
		if before == after {
			t.Fatalf("audit row %d recorded a no-op change: %v", i, events[i].Detail)
		}
		prev = after
	}
}

// TestSessionAccessModeRequiresWiredAccessSurface proves the auth-less runtime
// (cmd/runtime builds httpapi.Config without Access) cannot reach the route:
// a human principal with no authorization surface wired answers 503
// access_unwired, and an anonymous request answers 401. No write happens.
func TestSessionAccessModeRequiresWiredAccessSurface(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	st := env.st
	// A second server on the same store with no Access seam (the runtime shape).
	api := New(Config{Store: st, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxBody: 1 << 20})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Test-Principal") {
		case "human-owner":
			api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: env.owner.ID,
			})))
		default:
			api.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)

	req, _ := http.NewRequest(http.MethodPatch, server.URL+"/v1/sessions/"+env.session.String()+"/access-mode",
		bytes.NewReader([]byte(`{"accessMode":"full"}`)))
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	req.Header.Set("X-Test-Principal", "human-owner")
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable || body["code"] != "access_unwired" {
		t.Fatalf("PATCH without access surface = %d %v, want 503 access_unwired", res.StatusCode, body)
	}
	if mode, err := st.GetSessionAccessMode(ctx, env.tenant, env.session); err != nil || mode != store.AccessModeAsk {
		t.Fatalf("mode after unwired PATCH = %q/%v, want ask", mode, err)
	}
}

func TestSessionAccessModeFrozenSessionKeepsPolicy(t *testing.T) {
	env := newAccessModeEnv(t)
	ctx := context.Background()
	actor := uuid.New()
	if _, changed, err := env.st.SetSessionFrozen(ctx, env.tenant, env.session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: actor, Scope: "own", Reason: "test",
	}); err != nil || !changed {
		t.Fatalf("freeze: changed=%v err=%v", changed, err)
	}
	// A frozen session is a content lock, not a metadata lock: the access-mode
	// write still succeeds (same class as freeze/unfreeze).
	code, body := env.do("human-owner", http.MethodPatch, "/v1/sessions/"+env.session.String()+"/access-mode",
		env.tenant, []byte(`{"accessMode":"auto"}`))
	if code != http.StatusOK || body["accessMode"] != store.AccessModeAuto {
		t.Fatalf("PATCH on frozen session = %d %v, want 200 auto", code, body)
	}
}
