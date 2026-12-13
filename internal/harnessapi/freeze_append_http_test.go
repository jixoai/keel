package harnessapi

// P0 coverage for the three append paths review found unguarded
// (change keel-session-freeze): bot invoke, team start and trigger fire could
// append a user.message to a frozen session because their capability keys are
// bot.invoke / team_bot.manage / trigger.manage and the coverage gate only
// looked at session.write. These tests drive the real HTTP handlers over a
// real SQLite store, so they run on every CI platform (a skip is not coverage).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// appendGuardEnv is one tenant + one bot/team + one frozen session, with the
// real StartBotSession seam wired to the store through TurnStarter.
type appendGuardEnv struct {
	api     *Server
	st      *store.Store
	tenant  uuid.UUID
	session uuid.UUID
	bot     store.BotRecord
	team    store.TeamBotRecord
	account uuid.UUID
	commits int
}

func newAppendGuardEnv(t *testing.T, frozen bool) *appendGuardEnv {
	t.Helper()
	ctx := context.Background()
	st := openGuardTestStore(t)
	tenant, session, accountID := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "append-guard"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: accountID, Username: "owner", DisplayName: "Owner", Kind: "human",
	}); err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Captain"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: accountID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "guard-bot", Name: "Guard", ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: []byte(`{"providerId":"p","modelId":"m"}`),
		Harness:      []byte(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// A TeamBot must be properly sealed (revision + content hash stamped
	// together) or the handler refuses the start before reaching the guard.
	domain := botteam.TeamBot{
		ID: "guard-team", Name: "Team", Mission: "m",
		Roster: []botteam.RosterEntry{{BotID: bot.ID, Role: botteam.RosterRoleCaptain}},
	}
	domain.Seal()
	team, err := st.CreateTeamBot(ctx, store.TeamBotRecord{
		TenantID: tenant, ID: domain.ID, Name: domain.Name, Mission: domain.Mission,
		Roster: mustJSON(t, domain.Roster), Revision: int64(domain.Revision()), ContentHash: domain.Hash(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if frozen {
		if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
			Freeze: true, ActorAccountID: accountID, Scope: "own", Reason: "append guard", Now: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	env := &appendGuardEnv{st: st, tenant: tenant, session: session, bot: bot, team: team, account: accountID}

	// The real append seam: TurnStarter over the store, with the archived/frozen
	// guard wired exactly as cmd/keel wires it.
	starter := harnessext.NewTurnStarter(guardSessions{st: st}, &guardCommitter{env: env}, nil, testLogger())
	starter.Writes = st
	accessFake := &fakeAccess{
		principal: access.Principal{TenantID: tenant, AccountID: accountID},
		decisions: map[string]access.Decision{
			access.KeyBotInvoke:     {Allow: true, Key: access.KeyBotInvoke, Scope: access.ScopeOwn},
			access.KeyTeamBotManage: {Allow: true, Key: access.KeyTeamBotManage, Scope: access.ScopeOwn},
		},
	}
	env.api = New(Config{
		Identity:     st,
		SessionStore: st,
		Access:       accessFake,
		StartBotSession: func(ctx context.Context, request BotSessionRequest) (BotSessionResult, error) {
			return startBotTurn(ctx, starter, request)
		},
		Logger: testLogger(),
	})
	return env
}

type guardSessions struct{ st *store.Store }

func (g guardSessions) CreateSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	return g.st.CreateSession(ctx, tenantID, sessionID)
}
func (g guardSessions) SessionOwner(ctx context.Context, tenantID, sessionID uuid.UUID) (string, bool, error) {
	return g.st.SessionOwner(ctx, tenantID, sessionID)
}

type guardCommitter struct{ env *appendGuardEnv }

func (g *guardCommitter) Commit(_ context.Context, request kernel.CommitRequest) (kernel.Receipt, error) {
	g.env.commits++
	return kernel.Receipt{Seq: int64(g.env.commits), Kind: request.Kind}, nil
}
func (g *guardCommitter) Lookup(context.Context, kernel.Scope, kernel.KeyRef) (kernel.Receipt, bool, error) {
	return kernel.Receipt{}, false, nil
}

// startBotTurn is the production seam's shape (cmd/keel.newBotSessionStarter)
// minus the ownership write, which this fixture's session already has.
func startBotTurn(ctx context.Context, starter *harnessext.TurnStarter, request BotSessionRequest) (BotSessionResult, error) {
	result, err := starter.StartTurn(ctx, harnessext.StartTurnRequest{
		TenantID:  request.TenantID,
		SessionID: request.SessionID,
		Text:      request.Text,
		RequestID: request.RequestID,
	})
	if err != nil {
		return BotSessionResult{}, err
	}
	return BotSessionResult{SessionID: result.SessionID, Seq: result.Seq, RequestID: result.RequestID, Deduped: result.Deduped}, nil
}

func (e *appendGuardEnv) post(t *testing.T, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", e.tenant.String())
	rec := httptest.NewRecorder()
	e.api.ServeHTTP(rec, req)
	return rec
}

func (e *appendGuardEnv) assertNoTurn(t *testing.T) {
	t.Helper()
	if e.commits != 0 {
		t.Fatalf("commits = %d, want 0 (a frozen session gained a turn)", e.commits)
	}
	events, err := e.st.LoadEvents(context.Background(), e.tenant, e.session, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == string(kernel.KindUserMessage) {
			t.Fatalf("frozen session gained a user.message: %+v", event)
		}
	}
}

// TestBotInvokeOnFrozenSessionIsRefused covers P0 path 1.
func TestBotInvokeOnFrozenSessionIsRefused(t *testing.T) {
	env := newAppendGuardEnv(t, true)
	rec := env.post(t, "/v1/bots/"+env.bot.ID+"/invoke",
		`{"text":"append to a frozen session","sessionId":"`+env.session.String()+`"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("bot invoke on frozen = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = decodeJSON(t, rec, &body)
	if body["code"] != codeSessionFrozen {
		t.Fatalf("code = %v, want %s", body["code"], codeSessionFrozen)
	}
	env.assertNoTurn(t)

	// The permission check still ran first: a caller without bot.invoke gets
	// 403, never "frozen" (freeze is an additional refusal, not a bypass).
	env.api.cfg.Access = &fakeAccess{
		principal: access.Principal{TenantID: env.tenant, AccountID: env.account},
		decisions: map[string]access.Decision{
			access.KeyBotInvoke: {Allow: false, Key: access.KeyBotInvoke, Reason: access.ReasonMissingGrant},
		},
	}
	rec = env.post(t, "/v1/bots/"+env.bot.ID+"/invoke",
		`{"text":"x","sessionId":"`+env.session.String()+`"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bot invoke without the key = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestTeamStartOnFrozenSessionIsRefused covers P0 path 2.
func TestTeamStartOnFrozenSessionIsRefused(t *testing.T) {
	env := newAppendGuardEnv(t, true)
	rec := env.post(t, "/v1/team-bots/"+env.team.ID+"/start",
		`{"text":"append","sessionId":"`+env.session.String()+`"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("team start on frozen = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = decodeJSON(t, rec, &body)
	if body["code"] != codeSessionFrozen {
		t.Fatalf("code = %v, want %s", body["code"], codeSessionFrozen)
	}
	env.assertNoTurn(t)
}

// TestBotInvokeCreatesANewSessionWhenNotFrozen is the positive control: the
// guard must not refuse creation, or bot invoke's first call would break.
func TestBotInvokeCreatesANewSessionWhenNotFrozen(t *testing.T) {
	env := newAppendGuardEnv(t, false)
	rec := env.post(t, "/v1/bots/"+env.bot.ID+"/invoke", `{"text":"fresh"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bot invoke on a writable session = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	if env.commits != 1 {
		t.Fatalf("commits = %d, want 1", env.commits)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, into any) error {
	t.Helper()
	return json.Unmarshal(rec.Body.Bytes(), into)
}
