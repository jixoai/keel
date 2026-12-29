package harnessapi

// The human-created Bot session visibility regression on SQLite (#715).
//
// A session belongs to a Bot, whose Profile names the owning Account. When a
// human starts a conversation on a Bot (POST /v1/sessions {botId}) the Bot's
// Account owns the session while the human is created_by_account_id. The store
// writes an editor relation for that human creator (owner stays the Bot's
// Account); the list must not mark the session sharedWithMe for the creator,
// the Work bots projection must include it, and single-session read/write
// routes must authorize the creator while an unrelated account stays denied.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/store"
)

type creatorVisibilityEnv struct {
	t        *testing.T
	st       *store.Store
	tenant   uuid.UUID
	creator  store.AccountRecord
	outsider store.AccountRecord
	botAcct  store.AccountRecord
	super    store.AccountRecord
	bot      store.BotRecord
	server   *httptest.Server
}

func newCreatorVisibilitySQLiteEnv(t *testing.T) *creatorVisibilityEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "creator-visibility.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "creator-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	makeAccount := func(name, kind string) store.AccountRecord {
		t.Helper()
		account, err := st.CreateAccount(ctx, store.AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: kind,
		})
		if err != nil {
			t.Fatalf("create account %s: %v", name, err)
		}
		return account
	}
	super := makeAccount("super", "human")
	if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
		TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
		SubjectID: super.ID, PermissionKey: access.KeySessionShare,
		Scope: string(access.ScopeAll), GrantedBy: super.ID,
	}); err != nil {
		t.Fatalf("grant super session.share: %v", err)
	}
	super.IsSuperAdmin = true
	env := &creatorVisibilityEnv{
		t: t, st: st, tenant: tenant,
		creator:  makeAccount("creator", "human"),
		outsider: makeAccount("outsider", "human"),
		botAcct:  makeAccount("bot-owner", "bot"),
		super:    super,
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Support"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: env.botAcct.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: "support-" + tenant.String()[:8], Name: "Support",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":[]}`),
	}, env.botAcct.ID, env.botAcct.ID)
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	env.bot = bot
	// The creator holds the session keys at own scope (the direct editor
	// relation the creator owns); the outsider holds them at tenant scope,
	// which must not replace a relation.
	for _, grant := range []struct {
		accountID uuid.UUID
		key       string
		scope     access.Scope
	}{
		{env.creator.ID, access.KeySessionRead, access.ScopeOwn},
		{env.creator.ID, access.KeySessionWrite, access.ScopeOwn},
		{env.outsider.ID, access.KeySessionRead, access.ScopeTenant},
		{env.outsider.ID, access.KeySessionWrite, access.ScopeTenant},
	} {
		if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: grant.accountID, PermissionKey: grant.key, Scope: string(grant.scope),
			GrantedBy: env.creator.ID,
		}); err != nil {
			t.Fatalf("grant %s: %v", grant.key, err)
		}
	}
	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	api := New(Config{
		Identity: st, Access: bridge, Sessions: NewPGSessionLister(st),
		CheckpointPolicies: sessionpolicy.New(st, nil),
		SessionStore:       st,
		Logger:             testLogger(),
	})
	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-Test-Account")
		accountID, err := uuid.Parse(raw)
		if err != nil {
			t.Fatalf("X-Test-Account must be a uuid: %q", raw)
		}
		principal := auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: accountID,
			IsSuperAdmin: r.Header.Get("X-Test-Super") == "1",
		}
		r.Header.Del("X-Test-Account")
		r.Header.Del("X-Test-Super")
		r.Header.Set("X-Tenant-ID", tenant.String())
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	}))
	t.Cleanup(env.server.Close)
	return env
}

func (e *creatorVisibilityEnv) request(method, path string, account store.AccountRecord, body any) (int, map[string]any) {
	e.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Test-Account", account.ID.String())
	if account.IsSuperAdmin {
		req.Header.Set("X-Test-Super", "1")
	}
	res, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	decoded := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&decoded)
	return res.StatusCode, decoded
}

func (e *creatorVisibilityEnv) listSessions(account store.AccountRecord, query string) []map[string]any {
	e.t.Helper()
	status, body := e.request(http.MethodGet, "/v1/sessions"+query, account, nil)
	if status != http.StatusOK {
		e.t.Fatalf("list sessions%s = %d %v", query, status, body)
	}
	raw, _ := body["sessions"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		row, _ := item.(map[string]any)
		out = append(out, row)
	}
	return out
}

func TestHumanCreatedBotSessionCreatorVisibilitySQLite(t *testing.T) {
	env := newCreatorVisibilitySQLiteEnv(t)
	ctx := context.Background()
	sessionID := uuid.New()
	if err := env.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: env.tenant, SessionID: sessionID, BotID: env.bot.ID,
		AccountID: env.botAcct.ID, CreatedByAccountID: env.creator.ID,
	}); err != nil {
		t.Fatalf("CreateOwnedSession: %v", err)
	}

	// Ownership stays with the Bot's Account; the human creator gets a direct
	// editor relation (not owner) so their own session is readable/writable.
	ownership, err := env.st.GetSessionOwnership(ctx, env.tenant, sessionID)
	if err != nil || ownership.BotID != env.bot.ID || ownership.AccountID != env.botAcct.ID ||
		ownership.CreatedByAccountID != env.creator.ID {
		t.Fatalf("ownership = %+v err=%v", ownership, err)
	}
	if owner, found, err := env.st.SessionOwnerAccount(ctx, env.tenant, sessionID); err != nil || !found || owner != env.botAcct.ID {
		t.Fatalf("session owner account = %s found=%v err=%v", owner, found, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", sessionID.String(),
		store.RelationOwner, store.RelationSubjectAccount, env.botAcct.ID.String()); err != nil || !held {
		t.Fatalf("bot owner relation = %v err=%v", held, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", sessionID.String(),
		store.RelationEditor, store.RelationSubjectAccount, env.creator.ID.String()); err != nil || !held {
		t.Fatalf("creator editor relation = %v err=%v", held, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", sessionID.String(),
		store.RelationOwner, store.RelationSubjectAccount, env.creator.ID.String()); err != nil || held {
		t.Fatalf("creator must not hold the owner relation: %v err=%v", held, err)
	}

	// Creator's list: the row is mine (not sharedWithMe) even though the Bot's
	// Account owns it.
	rows := env.listSessions(env.creator, "")
	if len(rows) != 1 || rows[0]["sessionId"] != sessionID.String() {
		t.Fatalf("creator sessions = %v", rows)
	}
	if rows[0]["ownerAccountId"] != env.botAcct.ID.String() ||
		rows[0]["createdByAccountId"] != env.creator.ID.String() {
		t.Fatalf("creator row ownership = %v", rows[0])
	}
	if rows[0]["sharedWithMe"] != false || rows[0]["shared"] != false {
		t.Fatalf("creator row share flags = %v", rows[0])
	}
	// The Work bots projection includes it (it has no true share relation).
	botsRows := env.listSessions(env.creator, "?view=bots")
	if len(botsRows) != 1 || botsRows[0]["sessionId"] != sessionID.String() {
		t.Fatalf("creator bots view = %v", botsRows)
	}

	// Single-session read and continue-write work for the creator.
	policyPath := "/v1/sessions/" + sessionID.String() + "/checkpoint-policy"
	if status, body := env.request(http.MethodGet, policyPath, env.creator, nil); status != http.StatusOK {
		t.Fatalf("creator GET checkpoint-policy = %d %v", status, body)
	}
	if status, body := env.request(http.MethodPut, policyPath, env.creator, map[string]any{"maxCheckpoints": 1}); status != http.StatusOK {
		t.Fatalf("creator PUT checkpoint-policy = %d %v", status, body)
	}

	// An unrelated account with tenant-scoped keys gets neither the list row
	// nor the single-session route before an explicit share.
	if rows := env.listSessions(env.outsider, ""); len(rows) != 0 {
		t.Fatalf("outsider sessions leaked: %v", rows)
	}
	if status, body := env.request(http.MethodGet, policyPath, env.outsider, nil); status != http.StatusForbidden {
		t.Fatalf("outsider GET checkpoint-policy = %d %v, want 403", status, body)
	}
	if status, body := env.request(http.MethodPut, policyPath, env.outsider, map[string]any{"maxCheckpoints": 1}); status != http.StatusForbidden {
		t.Fatalf("outsider PUT checkpoint-policy = %d %v, want 403", status, body)
	}

	// A true share (granted by the Bot's Account to the outsider) still marks
	// the row sharedWithMe for the viewer, and Bots mode keeps excluding it.
	// The session share list omits the creator's self-granted editor relation:
	// the Bot's owner (here exercised through the super admin, who passes the
	// owner gate) sees only the explicit viewer share.
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "session", ResourceID: sessionID.String(),
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: env.outsider.ID.String(), CreatedBy: env.botAcct.ID,
	}); err != nil {
		t.Fatalf("share viewer: %v", err)
	}
	sharedRows := env.listSessions(env.outsider, "")
	if len(sharedRows) != 1 || sharedRows[0]["sharedWithMe"] != true || sharedRows[0]["shared"] != true {
		t.Fatalf("outsider shared rows = %v", sharedRows)
	}
	if bots := env.listSessions(env.outsider, "?view=bots"); len(bots) != 0 {
		t.Fatalf("outsider bots view must exclude the shared row: %v", bots)
	}
	// The creator still sees it as their own work, with the shared badge.
	creatorRows := env.listSessions(env.creator, "")
	if len(creatorRows) != 1 || creatorRows[0]["sharedWithMe"] != false || creatorRows[0]["shared"] != true {
		t.Fatalf("creator rows after share = %v", creatorRows)
	}
	// The session share list omits the creator's self-granted editor relation;
	// the super admin (who passes the owner gate) sees only the explicit viewer.
	status, body := env.request(http.MethodGet, "/v1/sessions/"+sessionID.String()+"/shares", env.super, nil)
	if status != http.StatusOK {
		t.Fatalf("super GET shares = %d %v", status, body)
	}
	shares, _ := body["shares"].([]any)
	if len(shares) != 1 {
		t.Fatalf("session shares = %v, want only the explicit outsider viewer", body["shares"])
	}
	share, _ := shares[0].(map[string]any)
	if share["subjectId"] != env.outsider.ID.String() || share["relation"] != "viewer" {
		t.Fatalf("share view = %v", share)
	}
	// The viewer reads but cannot write (viewer never implies editor).
	if status, body := env.request(http.MethodGet, policyPath, env.outsider, nil); status != http.StatusOK {
		t.Fatalf("outsider viewer GET checkpoint-policy = %d %v", status, body)
	}
	if status, body := env.request(http.MethodPut, policyPath, env.outsider, map[string]any{"maxCheckpoints": 1}); status != http.StatusForbidden {
		t.Fatalf("outsider viewer PUT checkpoint-policy = %d %v, want 403", status, body)
	}
}
