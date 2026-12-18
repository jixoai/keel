package harnessapi

// The first-phase captain contract (change keel-cu-ownerbot-team, tasks 3.1
// to 3.3): a captain is a text Bot with an optional configured thinking level
// its default model declares. The start gate runs before the session row so a
// refused captain never leaves a half-started session behind.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

func captainTestBot(id string, kind botteam.ModelKind, level botteam.ReasoningLevel, profileID uuid.UUID) botteam.Bot {
	return botteam.Bot{
		ID: id, Name: id, ProfileID: profileID, ModelKind: kind,
		DefaultModel:     botteam.ModelRef{ProviderID: "p", ModelID: "m"},
		DefaultReasoning: level,
	}
}

func reasoningCatalog(values ...string) stubCatalog {
	return stubCatalog{models: []modelcfg.ModelView{{
		ProviderID: "p", ModelID: "m",
		ProviderType: modelcfg.ProviderTypeLLM, Enabled: true, Executable: true,
		Options: modelcfg.OptionSpecs{
			ReasoningLevel: modelcfg.EnumSpec{Values: values},
		},
	}}}
}

// demoFamilyCatalog is the demo provider projection: one llm model, one
// decision model and one realtime model, exactly the family facts the captain
// gate reads.
func demoFamilyCatalog() stubCatalog {
	levels := func(values ...string) modelcfg.OptionSpecs {
		return modelcfg.OptionSpecs{ReasoningLevel: modelcfg.EnumSpec{Values: values}}
	}
	return stubCatalog{models: []modelcfg.ModelView{
		{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM, ProviderType: modelcfg.ProviderTypeLLM, Enabled: true, Executable: true, Options: levels("off", "low", "high")},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelDecision, ProviderType: modelcfg.ProviderTypeDecision, Enabled: true, Executable: true, Options: levels("off", "low", "high")},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelRealtime, ProviderType: modelcfg.ProviderTypeRealtime, Enabled: true, Executable: true, Options: levels("off", "low", "high")},
	}}
}

func TestCaptainModelFamilyGate(t *testing.T) {
	profileID := uuid.New()
	server := &Server{cfg: Config{Models: demoFamilyCatalog()}}
	bot := captainTestBot("captain", botteam.ModelKindText, botteam.ReasoningOff, profileID)
	bot.DefaultModel = botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM}
	if err := server.validateCaptain(bot); err != nil {
		t.Fatalf("llm captain rejected: %v", err)
	}

	for _, modelID := range []string{demo.ModelDecision, demo.ModelRealtime} {
		bot.DefaultModel.ModelID = modelID
		err := server.validateCaptain(bot)
		if !botteam.HasCode(err, botteam.CodeCaptainRequiresTextModel) {
			t.Fatalf("%s captain: err = %v, want code %s", modelID, err, botteam.CodeCaptainRequiresTextModel)
		}
		fields := botteam.FieldErrors(err)
		if len(fields) == 0 || fields[0].Field != "defaultModel" ||
			!strings.Contains(fields[0].Message, `captain "captain"`) {
			t.Fatalf("%s fields = %+v", modelID, fields)
		}
	}

	// The model label is text but resolves to a disabled model.
	disabled := demoFamilyCatalog()
	disabled.models[0].Enabled = false
	server.cfg.Models = disabled
	bot.DefaultModel.ModelID = demo.ModelLLM
	if err := server.validateCaptain(bot); !botteam.HasCode(err, botteam.CodeModelNotExecutable) {
		t.Fatalf("disabled model: err = %v, want %s", err, botteam.CodeModelNotExecutable)
	}

	// A model missing from a wired catalog is fail-closed, not shape-only.
	server.cfg.Models = reasoningCatalog("off")
	bot.DefaultModel = botteam.ModelRef{ProviderID: "p", ModelID: "missing"}
	if err := server.validateCaptain(bot); !botteam.HasCode(err, botteam.CodeModelNotExecutable) {
		t.Fatalf("missing model: err = %v, want %s", err, botteam.CodeModelNotExecutable)
	}
}

func TestValidateCaptainStartGate(t *testing.T) {
	profileID := uuid.New()
	server := &Server{cfg: Config{Models: reasoningCatalog("low", "high")}}

	// An off captain whose model does not declare off is refused with the
	// field the settings view renders.
	bot := captainTestBot("captain", botteam.ModelKindText, botteam.ReasoningOff, profileID)
	err := server.validateCaptain(bot)
	if !botteam.HasCode(err, botteam.CodeInvalidReasoningLevel) {
		t.Fatalf("unsupported off: err = %v, want code %s", err, botteam.CodeInvalidReasoningLevel)
	}
	fields := botteam.FieldErrors(err)
	if len(fields) == 0 || fields[0].Field != "defaultReasoning" {
		t.Fatalf("unsupported off fields = %+v", fields)
	}

	// A level the model declares passes, and so does the same captain once the
	// model declares off.
	bot.DefaultReasoning = botteam.ReasoningHigh
	if err := server.validateCaptain(bot); err != nil {
		t.Fatalf("declared high rejected: %v", err)
	}
	server.cfg.Models = reasoningCatalog("off", "low", "high")
	bot.DefaultReasoning = botteam.ReasoningOff
	if err := server.validateCaptain(bot); err != nil {
		t.Fatalf("declared off rejected: %v", err)
	}

	// A model outside the executable projection is refused: the start gate is
	// not the shape-only Bot write edge.
	bot.DefaultModel.ModelID = "not-in-the-catalog"
	if err := server.validateCaptain(bot); !botteam.HasCode(err, botteam.CodeModelNotExecutable) {
		t.Fatalf("unknown model: err = %v, want %s", err, botteam.CodeModelNotExecutable)
	}
	// No catalog seam keeps the domain-only rule (an embedded host).
	server.cfg.Models = nil
	bot.DefaultModel.ModelID = "m"
	if err := server.validateCaptain(bot); err != nil {
		t.Fatalf("nil catalog: %v", err)
	}

	// Realtime (and every other non-text kind) cannot captain.
	bot.ModelKind = botteam.ModelKindRealtime
	err = server.validateCaptain(bot)
	if !botteam.HasCode(err, botteam.CodeCaptainRequiresTextModel) {
		t.Fatalf("realtime captain: err = %v, want code %s", err, botteam.CodeCaptainRequiresTextModel)
	}
}

type captainStartEnv struct {
	t        *testing.T
	st       *store.Store
	tenant   uuid.UUID
	account  store.AccountRecord
	profile  store.ProfileRecord
	bot      store.BotRecord
	team     store.TeamBotRecord
	api      *Server
	started  int
	requests []BotSessionRequest
}

func newCaptainStartEnv(t *testing.T, models []modelcfg.ModelView) *captainStartEnv {
	t.Helper()
	ctx := context.Background()
	st := openGuardTestStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "captain-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "captain-owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Captain"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	bot := createCaptainTestBot(t, st, tenant, profile.ID, "captain-bot", "text", "off")
	team := createCaptainTestTeam(t, st, tenant, "captain-team", bot.ID)

	env := &captainStartEnv{
		t: t, st: st, tenant: tenant, account: account, profile: profile, bot: bot, team: team,
	}
	env.api = New(Config{
		Identity: st,
		Access: &fakeAccess{
			principal: access.Principal{TenantID: tenant, AccountID: account.ID},
			grants:    access.Grants{access.KeyTeamBotManage: access.ScopeTenant},
		},
		Models: stubCatalog{models: models},
		StartBotSession: func(_ context.Context, request BotSessionRequest) (BotSessionResult, error) {
			// The seam owns the session row, so a zero call count is the
			// assertion that the refusal created no half-started session.
			env.started++
			env.requests = append(env.requests, request)
			return BotSessionResult{SessionID: uuid.New(), Seq: 1, RequestID: "req"}, nil
		},
		Logger: testLogger(),
	})
	return env
}

func createCaptainTestBot(t *testing.T, st *store.Store, tenant, profileID uuid.UUID, id, kind, level string) store.BotRecord {
	t.Helper()
	return createCaptainTestBotWithModel(t, st, tenant, profileID, id, kind, level, "p", "m")
}

func createCaptainTestBotWithModel(t *testing.T, st *store.Store, tenant, profileID uuid.UUID, id, kind, level, providerID, modelID string) store.BotRecord {
	t.Helper()
	model, err := json.Marshal(botteam.ModelRef{ProviderID: providerID, ModelID: modelID})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(context.Background(), store.BotRecord{
		TenantID: tenant, ID: id, Name: id, ProfileID: profileID, ModelKind: kind,
		DefaultModel:     model,
		DefaultReasoning: level,
		Harness:          []byte(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatalf("create bot %s: %v", id, err)
	}
	return bot
}

func createCaptainTestTeam(t *testing.T, st *store.Store, tenant uuid.UUID, id, captainID string) store.TeamBotRecord {
	t.Helper()
	domain := botteam.TeamBot{
		ID: id, Name: "Team", Mission: "resolve tickets",
		Roster: []botteam.RosterEntry{{BotID: captainID, Role: botteam.RosterRoleCaptain}},
	}
	domain.Seal()
	team, err := st.CreateTeamBot(context.Background(), store.TeamBotRecord{
		TenantID: tenant, ID: domain.ID, Name: domain.Name, Mission: domain.Mission,
		Roster: mustJSON(t, domain.Roster), Revision: int64(domain.Revision()), ContentHash: domain.Hash(),
	})
	if err != nil {
		t.Fatalf("create team %s: %v", id, err)
	}
	return team
}

func (e *captainStartEnv) post(t *testing.T, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", e.tenant.String())
	rec := httptest.NewRecorder()
	e.api.ServeHTTP(rec, req)
	return rec
}

func firstField(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := decodeJSON(t, rec, &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	fields, _ := body["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("response carries no fields: %v", body)
	}
	first, _ := fields[0].(map[string]any)
	return first
}

func TestCaptainStartRefusesUnsupportedOffWithoutSession(t *testing.T) {
	env := newCaptainStartEnv(t, reasoningCatalog("low", "high").models)
	rec := env.post(t, "/v1/team-bots/"+env.team.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported off = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	field := firstField(t, rec)
	if field["field"] != "defaultReasoning" || field["code"] != botteam.CodeInvalidReasoningLevel {
		t.Fatalf("unsupported off field = %v", field)
	}
	if env.started != 0 {
		t.Fatalf("start seam called %d times, want 0 (half-started session)", env.started)
	}
}

func TestCaptainStartAcceptsDeclaredOff(t *testing.T) {
	env := newCaptainStartEnv(t, reasoningCatalog("off", "low", "high").models)
	rec := env.post(t, "/v1/team-bots/"+env.team.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("declared off = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	if env.started != 1 {
		t.Fatalf("start seam called %d times, want 1", env.started)
	}
}

// TestCaptainStartUsesFirstCaptainInRosterOrder pins task 2.1's multi-captain
// rule at the start edge: the first captain in roster order is active, a later
// captain is an ordinary member tool, and only the active captain's contract is
// judged. The session seam receives the active captain, so the session ownership
// (and the frozen run trace) names the same Bot the response reports.
func TestCaptainStartUsesFirstCaptainInRosterOrder(t *testing.T) {
	env := newCaptainStartEnv(t, reasoningCatalog("off", "low", "high").models)
	worker := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID, "worker-bot", "text", "off")
	// The later captain is deliberately a realtime Bot: it is a member tool,
	// not a captain, so the captain contract must not judge it.
	later := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID, "later-captain", "realtime", "")

	domain := botteam.TeamBot{
		ID: "multi-captain-team", Name: "Multi", Mission: "resolve tickets",
		Roster: []botteam.RosterEntry{
			{BotID: worker.ID, Role: botteam.RosterRoleMember},
			{BotID: env.bot.ID, Role: botteam.RosterRoleCaptain},
			{BotID: later.ID, Role: botteam.RosterRoleCaptain},
		},
	}
	domain.Seal()
	team, err := env.st.CreateTeamBot(context.Background(), store.TeamBotRecord{
		TenantID: env.tenant, ID: domain.ID, Name: domain.Name, Mission: domain.Mission,
		Roster: mustJSON(t, domain.Roster), Revision: int64(domain.Revision()), ContentHash: domain.Hash(),
	})
	if err != nil {
		t.Fatalf("create multi-captain team: %v", err)
	}

	rec := env.post(t, "/v1/team-bots/"+team.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("multi-captain start = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	var body struct {
		CaptainBotID string `json:"captainBotId"`
		TeamBotID    string `json:"teamBotId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode start body: %v", err)
	}
	if body.CaptainBotID != env.bot.ID || body.TeamBotID != team.ID {
		t.Fatalf("start response = %+v, want captain %q of team %q", body, env.bot.ID, team.ID)
	}
	if env.started != 1 {
		t.Fatalf("start seam called %d times, want 1", env.started)
	}
	request := env.requests[0]
	if request.BotID != env.bot.ID || request.TeamBotID != team.ID {
		t.Fatalf("session request = %+v, want active captain %q of team %q", request, env.bot.ID, team.ID)
	}
	if request.BotID == later.ID {
		t.Fatal("a later captain seat started the team")
	}
}

func TestRealtimeCaptainIsRefusedAtConfigAndStart(t *testing.T) {
	env := newCaptainStartEnv(t, reasoningCatalog("off", "low", "high").models)
	rtBot := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID, "realtime-bot", "realtime", "")

	// Configuration: a roster naming a realtime captain is refused and no team
	// is written.
	rec := env.post(t, "/v1/team-bots", `{"teamBotId":"rt-team","name":"RT","mission":"m","roster":[{"botId":"realtime-bot","role":"captain"}]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("realtime captain create = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if field := firstField(t, rec); field["code"] != botteam.CodeCaptainRequiresTextModel {
		t.Fatalf("realtime captain field = %v", field)
	}
	if _, err := env.st.GetTeamBot(context.Background(), env.tenant, "rt-team"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("refused captain still created a team: %v", err)
	}

	// Start: a team stored with a realtime captain (written before the gate) is
	// refused before the session seam runs.
	rtTeam := createCaptainTestTeam(t, env.st, env.tenant, "rt-start-team", rtBot.ID)
	rec = env.post(t, "/v1/team-bots/"+rtTeam.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("realtime captain start = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if field := firstField(t, rec); field["code"] != botteam.CodeCaptainRequiresTextModel {
		t.Fatalf("realtime captain start field = %v", field)
	}
	if env.started != 0 {
		t.Fatalf("start seam called %d times, want 0", env.started)
	}
}

// P2-2: a wired catalog that cannot resolve the captain's default model is a
// start refusal, not a deferred attempt failure.
func TestCaptainStartRefusesUnresolvedModelWithoutSession(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	env.bot = createCaptainTestBotWithModel(t, env.st, env.tenant, env.profile.ID,
		"missing-model-bot", "text", "off", demo.ProviderID, "demo-missing")
	env.team = createCaptainTestTeam(t, env.st, env.tenant, "missing-model-team", env.bot.ID)

	rec := env.post(t, "/v1/team-bots/"+env.team.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing model = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if field := firstField(t, rec); field["code"] != botteam.CodeModelNotExecutable {
		t.Fatalf("missing model field = %v", field)
	}
	if env.started != 0 {
		t.Fatalf("start seam called %d times, want 0", env.started)
	}
}

// P1-1: the Bot's modelKind label is text, but its default model is a decision
// or realtime family model: configuration and start both refuse it.
func TestCaptainModelFamilyIsRefusedAtConfigAndStart(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	for _, family := range []struct{ modelID, botID, teamID string }{
		{demo.ModelDecision, "decision-bot", "decision-team"},
		{demo.ModelRealtime, "realtime-family-bot", "realtime-family-team"},
	} {
		bot := createCaptainTestBotWithModel(t, env.st, env.tenant, env.profile.ID,
			family.botID, "text", "off", demo.ProviderID, family.modelID)

		rec := env.post(t, "/v1/team-bots",
			`{"teamBotId":"`+family.teamID+`","name":"Family","mission":"m","roster":[{"botId":"`+family.botID+`","role":"captain"}]}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s config = %d, want 400 (body %s)", family.modelID, rec.Code, rec.Body.String())
		}
		if field := firstField(t, rec); field["code"] != botteam.CodeCaptainRequiresTextModel {
			t.Fatalf("%s config field = %v", family.modelID, field)
		}
		if _, err := env.st.GetTeamBot(context.Background(), env.tenant, family.teamID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s config still created a team: %v", family.modelID, err)
		}

		// A team stored before the gate existed still cannot start.
		team := createCaptainTestTeam(t, env.st, env.tenant, family.teamID+"-stored", bot.ID)
		rec = env.post(t, "/v1/team-bots/"+team.ID+"/start", `{"text":"go"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s start = %d, want 400 (body %s)", family.modelID, rec.Code, rec.Body.String())
		}
		if field := firstField(t, rec); field["code"] != botteam.CodeCaptainRequiresTextModel {
			t.Fatalf("%s start field = %v", family.modelID, field)
		}
		if env.started != 0 {
			t.Fatalf("%s start seam called %d times, want 0", family.modelID, env.started)
		}
	}
}

// P2-1: a captain Bot that names no level gets the no-thinking default; the
// shared policy validates the applied level against the model.
func TestCaptainStartAppliesNoThinkingDefault(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	env.bot = createCaptainTestBotWithModel(t, env.st, env.tenant, env.profile.ID,
		"default-bot", "text", "", demo.ProviderID, demo.ModelLLM)
	env.team = createCaptainTestTeam(t, env.st, env.tenant, "default-team", env.bot.ID)

	rec := env.post(t, "/v1/team-bots/"+env.team.ID+"/start", `{"text":"go"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("no-level captain = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	if env.started != 1 {
		t.Fatalf("start seam called %d times, want 1", env.started)
	}
}

// D4: a decision model is a capability endpoint, never a session subject. A Bot
// whose model kind is decision is refused before the session seam runs; the
// captain gate already refuses it for a team start (task 3.3).
func TestDecisionKindBotCannotOwnASession(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	bot := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID,
		"decision-session-bot", "decision", "")

	rec := env.post(t, "/v1/bots/"+bot.ID+"/invoke", `{"text":"go"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("decision bot invoke = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if err := decodeJSON(t, rec, &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "decision_model_not_session_subject" {
		t.Fatalf("code = %q", body.Code)
	}
	if !strings.Contains(body.Message, "decision_ask") {
		t.Fatalf("message does not point at the capability tool: %q", body.Message)
	}
	if env.started != 0 {
		t.Fatalf("session seam called %d times, want 0 (half-started session)", env.started)
	}
}

// P1: modelKind is a case-insensitive vocabulary token. The HTTP write path
// stores the canonical token, and the invoke guard is case-insensitive so a
// row written another way (or an earlier one) still cannot own a session.
func TestDecisionModelKindCaseVariantsCannotOwnSessions(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Tenant-ID", env.tenant.String())
		rec := httptest.NewRecorder()
		env.api.ServeHTTP(rec, req)
		return rec
	}
	assertInvokeRefused := func(botID string) {
		t.Helper()
		started := env.started
		rec := do(http.MethodPost, "/v1/bots/"+botID+"/invoke", `{"text":"go"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invoke %s = %d, want 400 (body %s)", botID, rec.Code, rec.Body.String())
		}
		var refusal struct {
			Code string `json:"code"`
		}
		if err := decodeJSON(t, rec, &refusal); err != nil {
			t.Fatal(err)
		}
		if refusal.Code != "decision_model_not_session_subject" {
			t.Fatalf("invoke %s code = %q", botID, refusal.Code)
		}
		if env.started != started {
			t.Fatalf("session seam called %d times for %s, want 0", env.started-started, botID)
		}
	}

	for index, variant := range []string{"Decision", "DECISION", "  Decision  "} {
		botID := fmt.Sprintf("case-decision-%d", index)
		body := fmt.Sprintf(`{"botId":%q,"name":"Case","profileId":%q,"modelKind":%q,"defaultModel":{"providerId":"p","modelId":"m"}}`,
			botID, env.profile.ID, variant)
		rec := do(http.MethodPost, "/v1/bots", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %q = %d, want 201 (body %s)", variant, rec.Code, rec.Body.String())
		}
		stored, err := env.st.GetBot(context.Background(), env.tenant, botID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.ModelKind != "decision" {
			t.Fatalf("create %q stored modelKind = %q, want the canonical decision", variant, stored.ModelKind)
		}
		assertInvokeRefused(botID)
	}

	// A PATCH to a mixed-case decision kind is also canonicalized and refused.
	bot := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID, "case-update-bot", "text", "")
	rec := do(http.MethodPatch, "/v1/bots/"+bot.ID, `{"modelKind":"dEcIsIoN"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	stored, err := env.st.GetBot(context.Background(), env.tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ModelKind != "decision" {
		t.Fatalf("update stored modelKind = %q, want the canonical decision", stored.ModelKind)
	}
	assertInvokeRefused(bot.ID)
}

// P1: a row written before the write path normalized modelKind still cannot own
// a session. The guard reads the stored value case-insensitively.
func TestMixedCaseStoredDecisionKindCannotOwnASession(t *testing.T) {
	env := newCaptainStartEnv(t, demoFamilyCatalog().models)
	bot := createCaptainTestBot(t, env.st, env.tenant, env.profile.ID, "legacy-case-bot", "text", "")
	// Simulate a historical row written with the raw token.
	stored, err := env.st.GetBot(context.Background(), env.tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.ModelKind = "DECISION"
	if _, err := env.st.UpdateBot(context.Background(), stored, false); err != nil {
		t.Fatal(err)
	}

	rec := env.post(t, "/v1/bots/"+bot.ID+"/invoke", `{"text":"go"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("legacy mixed-case invoke = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if env.started != 0 {
		t.Fatalf("session seam called %d times, want 0", env.started)
	}
}

// P1: the sub-agent spawn route surfaces the ownership seam's decision-model
// refusal as the same typed 400 the other session producers use.
func TestWriteSubagentErrorDecisionModelIsTyped(t *testing.T) {
	rec := httptest.NewRecorder()
	writeSubagentError(rec, fmt.Errorf("spawn: %w", store.ErrDecisionModelSessionSubject))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(t, rec, &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "decision_model_not_session_subject" {
		t.Fatalf("code = %q", body.Code)
	}
}
