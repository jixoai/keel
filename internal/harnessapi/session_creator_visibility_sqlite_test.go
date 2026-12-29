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
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/store"
)

type creatorVisibilityEnv struct {
	t          *testing.T
	st         *store.Store
	tenant     uuid.UUID
	creator    store.AccountRecord
	outsider   store.AccountRecord
	botAcct    store.AccountRecord
	super      store.AccountRecord
	bot        store.BotRecord
	server     *httptest.Server
	startCalls int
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
		StartBotSession: func(ctx context.Context, request BotSessionRequest) (BotSessionResult, error) {
			env.startCalls++
			sessionID := request.SessionID
			if sessionID == uuid.Nil {
				sessionID = uuid.New()
			}
			if err := env.st.CreateOwnedSession(ctx, store.SessionOwnership{
				TenantID: request.TenantID, SessionID: sessionID, BotID: request.BotID,
				AccountID: request.AccountID, CreatedByAccountID: request.ActorAccountID,
				TeamBotID: request.TeamBotID,
			}); err != nil {
				return BotSessionResult{}, err
			}
			requestID := request.RequestID
			if requestID == "" {
				requestID = uuid.NewString()
			}
			return BotSessionResult{SessionID: sessionID, Seq: 1, RequestID: requestID}, nil
		},
		Logger: testLogger(),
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

// TestBotInvokeSuppliedVictimSessionIDRefusedSQLite is the P0 negative control
// for the #715 review: a bot viewer holding bot.invoke (and nothing else on the
// session) must not be able to append to a victim's existing session by
// passing its sessionId to POST /v1/bots/{id}/invoke or
// POST /v1/team-bots/{id}/start, and must not gain an editor relation from the
// attempt. Only a caller with session.write on the existing session may reuse
// it; a fresh sessionId is still created.
func TestBotInvokeSuppliedVictimSessionIDRefusedSQLite(t *testing.T) {
	env := newCreatorVisibilitySQLiteEnv(t)
	ctx := context.Background()
	// The victim is the bot account itself: it owns the session through the
	// owner relation. The attacker holds bot.invoke on the bot (viewer) and no
	// relation to the victim's session.
	attacker := env.outsider
	if _, err := env.st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
		TenantID: env.tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
		SubjectID: attacker.ID, PermissionKey: access.KeyBotInvoke,
		Scope: string(access.ScopeOwn), GrantedBy: env.creator.ID,
	}); err != nil {
		t.Fatalf("grant attacker bot.invoke: %v", err)
	}
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "bot", ResourceID: env.bot.ID,
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: attacker.ID.String(), CreatedBy: env.botAcct.ID,
	}); err != nil {
		t.Fatalf("share bot viewer: %v", err)
	}
	// The Bot's Account owns the bot and holds bot.invoke + session.write (the
	// owner path positive control below).
	for _, key := range []string{access.KeyBotInvoke, access.KeySessionWrite} {
		if _, err := env.st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: env.tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: env.botAcct.ID, PermissionKey: key,
			Scope: string(access.ScopeOwn), GrantedBy: env.botAcct.ID,
		}); err != nil {
			t.Fatalf("grant bot owner %s: %v", key, err)
		}
	}
	victimSession := uuid.New()
	if err := env.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: env.tenant, SessionID: victimSession, BotID: env.bot.ID,
		AccountID: env.botAcct.ID, CreatedByAccountID: env.botAcct.ID,
	}); err != nil {
		t.Fatalf("victim session: %v", err)
	}
	// Grants for the attacker: bot.invoke only, no session.write (bot viewer's
	// key at own scope comes with the bot relation); a second grant with
	// session.write is required for the team-manage path below.
	before := env.startCalls

	// Attack 1: invoke with the victim's sessionId.
	status, body := env.request(http.MethodPost, "/v1/bots/"+env.bot.ID+"/invoke", attacker, map[string]any{
		"text": "hijack", "sessionId": victimSession.String(),
	})
	if status != http.StatusForbidden {
		t.Fatalf("cross-account invoke with victim sessionId = %d %v, want 403", status, body)
	}
	if env.startCalls != before {
		t.Fatalf("start seam called %d times on refused invoke, want %d", env.startCalls-before, 0)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", victimSession.String(),
		store.RelationEditor, store.RelationSubjectAccount, attacker.ID.String()); err != nil || held {
		t.Fatalf("attacker editor relation after refused invoke = %v err=%v, want false", held, err)
	}
	ownership, err := env.st.GetSessionOwnership(ctx, env.tenant, victimSession)
	if err != nil || ownership.CreatedByAccountID != env.botAcct.ID || ownership.BotID != env.bot.ID {
		t.Fatalf("victim ownership after refused invoke = %+v err=%v", ownership, err)
	}

	// A fresh sessionId from the same attacker still creates the attacker's
	// own session through the invoke path.
	freshID := uuid.New()
	status, body = env.request(http.MethodPost, "/v1/bots/"+env.bot.ID+"/invoke", attacker, map[string]any{
		"text": "hello", "sessionId": freshID.String(),
	})
	if status != http.StatusCreated {
		t.Fatalf("fresh invoke = %d %v, want 201", status, body)
	}
	if body["sessionId"] != freshID.String() {
		t.Fatalf("fresh invoke sessionId = %v", body)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", freshID.String(),
		store.RelationEditor, store.RelationSubjectAccount, attacker.ID.String()); err != nil || !held {
		t.Fatalf("fresh creator editor relation = %v err=%v, want true", held, err)
	}
	// Replaying the victim's sessionId as the same attacker after the fresh
	// call is still refused (the id must not be re-created under a new creator).
	status, body = env.request(http.MethodPost, "/v1/bots/"+env.bot.ID+"/invoke", attacker, map[string]any{
		"text": "hijack again", "sessionId": victimSession.String(),
	})
	if status != http.StatusForbidden {
		t.Fatalf("repeat cross-account invoke = %d %v, want 403", status, body)
	}

	// The bot owner can reuse its own session through the invoke path.
	status, body = env.request(http.MethodPost, "/v1/bots/"+env.bot.ID+"/invoke", env.botAcct, map[string]any{
		"text": "continue", "sessionId": victimSession.String(),
	})
	if status != http.StatusCreated {
		t.Fatalf("owner invoke existing session = %d %v, want 201", status, body)
	}
}

// TestTeamStartSuppliedVictimSessionIDRefusedSQLite mirrors the bot-invoke
// case on POST /v1/team-bots/{id}/start: a caller holding team_bot.manage on a
// team plus bot.invoke on its captain (but no write relation on the victim's
// session) cannot append to the victim's session by supplying its id.
func TestTeamStartSuppliedVictimSessionIDRefusedSQLite(t *testing.T) {
	env := newCreatorVisibilitySQLiteEnv(t)
	ctx := context.Background()
	attacker := env.outsider
	// attacker manages its own team and can invoke the captain Bot.
	for _, key := range []string{access.KeyBotInvoke, access.KeyTeamBotManage} {
		if _, err := env.st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: env.tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: attacker.ID, PermissionKey: key,
			Scope: string(access.ScopeOwn), GrantedBy: attacker.ID,
		}); err != nil {
			t.Fatalf("grant attacker %s: %v", key, err)
		}
	}
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "bot", ResourceID: env.bot.ID,
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: attacker.ID.String(), CreatedBy: env.botAcct.ID,
	}); err != nil {
		t.Fatalf("share bot viewer: %v", err)
	}
	teamDomain := botteam.NewTeamBot("attacker-team", "Attacker Team", "test guard")
	teamDomain.Roster = []botteam.RosterEntry{{BotID: env.bot.ID, Role: botteam.RosterRoleCaptain}}
	teamDomain.Seal()
	team, err := env.st.CreateTeamBotWithOwner(ctx, store.TeamBotRecord{
		TenantID: env.tenant, ID: teamDomain.ID, Name: teamDomain.Name, Mission: teamDomain.Mission,
		Roster: mustJSON(t, teamDomain.Roster), Revision: int64(teamDomain.Revision()), ContentHash: teamDomain.Hash(),
	}, attacker.ID, attacker.ID)
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	victimSession := uuid.New()
	if err := env.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: env.tenant, SessionID: victimSession, BotID: env.bot.ID,
		AccountID: env.botAcct.ID, CreatedByAccountID: env.botAcct.ID,
	}); err != nil {
		t.Fatalf("victim session: %v", err)
	}
	before := env.startCalls
	status, body := env.request(http.MethodPost, "/v1/team-bots/"+team.ID+"/start", attacker, map[string]any{
		"text": "hijack", "sessionId": victimSession.String(),
	})
	if status != http.StatusForbidden {
		t.Fatalf("cross-account team start with victim sessionId = %d %v, want 403", status, body)
	}
	if env.startCalls != before {
		t.Fatalf("start seam called %d times on refused team start, want 0", env.startCalls-before)
	}
	ownership, err := env.st.GetSessionOwnership(ctx, env.tenant, victimSession)
	if err != nil || ownership.CreatedByAccountID != env.botAcct.ID || ownership.BotID != env.bot.ID {
		t.Fatalf("victim ownership after refused team start = %+v err=%v", ownership, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", victimSession.String(),
		store.RelationEditor, store.RelationSubjectAccount, attacker.ID.String()); err != nil || held {
		t.Fatalf("attacker editor relation after refused team start = %v err=%v, want false", held, err)
	}
	// A fresh session id through the same team start succeeds.
	freshID := uuid.New()
	status, body = env.request(http.MethodPost, "/v1/team-bots/"+team.ID+"/start", attacker, map[string]any{
		"text": "go", "sessionId": freshID.String(),
	})
	if status != http.StatusCreated {
		t.Fatalf("fresh team start = %d %v, want 201", status, body)
	}
}
