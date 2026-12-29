package servicehost

// The execution binding over the Bot/TeamBot identity graph (A4.2b3a): a
// selection names a Bot or TeamBot, the resolver reads Bot + Profile + Role +
// TeamBot, and the surface is the Role/Harness prompt, the Harness tool
// whitelist and the Bot's default model. A session must be owned by a Bot;
// an unowned pre-A4 session is refused (fail closed).

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/captain"
	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

type fakeBindingReader struct {
	bots      map[string]store.BotRecord
	teams     map[string]store.TeamBotRecord
	profiles  map[uuid.UUID]store.ProfileRecord
	roles     map[uuid.UUID]store.RoleRecord
	ownership map[uuid.UUID]store.SessionOwnership
}

func (f *fakeBindingReader) GetBot(_ context.Context, tenantID uuid.UUID, botID string) (store.BotRecord, error) {
	record, ok := f.bots[botID]
	if !ok || record.TenantID != tenantID {
		return store.BotRecord{}, store.ErrNotFound
	}
	return record, nil
}

func (f *fakeBindingReader) GetTeamBot(_ context.Context, tenantID uuid.UUID, teamBotID string) (store.TeamBotRecord, error) {
	record, ok := f.teams[teamBotID]
	if !ok || record.TenantID != tenantID {
		return store.TeamBotRecord{}, store.ErrNotFound
	}
	return record, nil
}

func (f *fakeBindingReader) GetProfile(_ context.Context, tenantID, profileID uuid.UUID) (store.ProfileRecord, error) {
	record, ok := f.profiles[profileID]
	if !ok || record.TenantID != tenantID {
		return store.ProfileRecord{}, store.ErrNotFound
	}
	return record, nil
}

func (f *fakeBindingReader) GetRole(_ context.Context, tenantID, roleID uuid.UUID) (store.RoleRecord, error) {
	record, ok := f.roles[roleID]
	if !ok || record.TenantID != tenantID {
		return store.RoleRecord{}, store.ErrNotFound
	}
	return record, nil
}

func (f *fakeBindingReader) GetSessionOwnership(_ context.Context, tenantID, sessionID uuid.UUID) (store.SessionOwnership, error) {
	record, ok := f.ownership[sessionID]
	if !ok || record.TenantID != tenantID {
		return store.SessionOwnership{}, store.ErrNotFound
	}
	return record, nil
}

type bindingFixture struct {
	tenant  uuid.UUID
	account uuid.UUID
	role    store.RoleRecord
	profile store.ProfileRecord
	reader  *fakeBindingReader
}

func newBindingFixture(t *testing.T) *bindingFixture {
	t.Helper()
	tenant, account, roleID, profileID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	role := store.RoleRecord{TenantID: tenant, ID: roleID, Name: "Reviewer", Instruction: "You review drafts."}
	profile := store.ProfileRecord{TenantID: tenant, ID: profileID, AccountID: account, RoleID: roleID}
	reader := &fakeBindingReader{
		bots:      map[string]store.BotRecord{},
		teams:     map[string]store.TeamBotRecord{},
		profiles:  map[uuid.UUID]store.ProfileRecord{profileID: profile},
		roles:     map[uuid.UUID]store.RoleRecord{roleID: role},
		ownership: map[uuid.UUID]store.SessionOwnership{},
	}
	return &bindingFixture{tenant: tenant, account: account, role: role, profile: profile, reader: reader}
}

func (f *bindingFixture) addBot(t *testing.T, id, name string, archived bool, tools []string, instruction string) store.BotRecord {
	t.Helper()
	return f.addBotWith(t, id, name, archived, "text", botteam.ModelRef{
		ProviderID: "magpie", ModelID: "bailian-token-plan/qwen3.8-flash",
	}, "", tools, instruction)
}

// addBotWith is addBot with the model facts a captain test needs to vary.
func (f *bindingFixture) addBotWith(t *testing.T, id, name string, archived bool, kind string, model botteam.ModelRef, level string, tools []string, instruction string) store.BotRecord {
	t.Helper()
	rawModel, _ := json.Marshal(model)
	harness, _ := json.Marshal(botteam.Harness{
		Tools: tools,
		Context: botteam.HarnessContext{
			Instruction: instruction,
			Permissions: []string{"session.read"},
		},
	})
	record := store.BotRecord{
		TenantID: f.tenant, ID: id, Name: name, ProfileID: f.profile.ID,
		ModelKind: kind, DefaultModel: rawModel, DefaultReasoning: level,
		Harness: harness, Archived: archived,
	}
	f.reader.bots[id] = record
	return record
}

func (f *bindingFixture) addTeam(t *testing.T, id, mission string, archived bool, roster ...botteam.RosterEntry) store.TeamBotRecord {
	t.Helper()
	team := botteam.NewTeamBot(id, "Team "+id, mission)
	team.Roster = roster
	team.Archived = archived
	team.Seal()
	raw, err := json.Marshal(team)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Revision uint64 `json:"revision"`
		Hash     string `json:"hash"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	rosterRaw, _ := json.Marshal(team.Roster)
	record := store.TeamBotRecord{
		TenantID: f.tenant, ID: id, Name: team.Name, Mission: mission,
		Roster: rosterRaw, Revision: int64(wire.Revision), ContentHash: wire.Hash, Archived: archived,
	}
	f.reader.teams[id] = record
	return record
}

func (f *bindingFixture) ownSession(sessionID uuid.UUID, botID, teamBotID string) {
	f.reader.ownership[sessionID] = store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: botID,
		AccountID: f.account, CreatedByAccountID: f.account, TeamBotID: teamBotID,
	}
}

func TestLoadBotBindingPromptToolsAndModel(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "support-1", "Support One", false, []string{"bash", "read"}, "Answer support tickets.")
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"botId":"support-1"}`))
	if err != nil {
		t.Fatalf("LoadBinding: %v", err)
	}
	if !binding.Bound() || binding.Bot.ID != "support-1" {
		t.Fatalf("binding = %+v", binding)
	}
	wantPrompt := "You review drafts.\n\nAnswer support tickets."
	if got := binding.PromptText(); got != wantPrompt {
		t.Fatalf("prompt = %q, want %q", got, wantPrompt)
	}
	tools := binding.ToolIDs()
	if tools == nil || !tools["bash"] || !tools["read"] || len(tools) != 2 {
		t.Fatalf("tools = %+v, want bash+read", tools)
	}
	model := binding.effectiveDefaultModel()
	if model.ProviderID != "magpie" || model.ModelID != "bailian-token-plan/qwen3.8-flash" {
		t.Fatalf("model = %+v", model)
	}
}

func TestLoadBotBindingPromptDeduplicatesAndEmptyToolsGrantNothing(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "same", "Same", false, nil, "You review drafts.")
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"botId":"same"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := binding.PromptText(); got != "You review drafts." {
		t.Fatalf("duplicate prompt = %q", got)
	}
	tools := binding.ToolIDs()
	if tools == nil {
		t.Fatal("an empty Harness must yield an empty non-nil map (grant nothing, not everything)")
	}
	if len(tools) != 0 {
		t.Fatalf("tools = %+v, want empty", tools)
	}
}

func TestLoadBindingRefusesMissingArchivedAndBrokenBots(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "archived", "Archived", true, []string{"bash"}, "")
	for _, tc := range []struct {
		name      string
		selection string
		want      string
	}{
		{"missing", `{"botId":"ghost"}`, "does not exist"},
		{"archived", `{"botId":"archived"}`, "is archived"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant, json.RawMessage(tc.selection))
			if !errors.Is(err, ErrBindingMissing) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadTeamBotBindingCaptainAndMembers(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "captain", "Captain", false, []string{"bash"}, "Lead the team.")
	fixture.addBot(t, "member", "Member", false, []string{"read"}, "Do the work.")
	fixture.addTeam(t, "support-team", "Resolve tickets within 24h.", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "member", Role: botteam.RosterRoleMember},
	)
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"teamBotId":"support-team"}`))
	if err != nil {
		t.Fatalf("LoadBinding: %v", err)
	}
	if binding.Bot.ID != "captain" || binding.TeamBot == nil || binding.TeamBot.ID != "support-team" {
		t.Fatalf("binding = %+v", binding)
	}
	if binding.Mission() != "Resolve tickets within 24h." {
		t.Fatalf("mission = %q", binding.Mission())
	}
	if binding.TeamBotRevision == 0 || binding.TeamBotHash == "" {
		t.Fatalf("team seal not frozen: %d/%q", binding.TeamBotRevision, binding.TeamBotHash)
	}
	if len(binding.Members) != 1 || binding.Members[0].BotID != "member" {
		t.Fatalf("members = %+v, want member only", binding.Members)
	}
	// The captain seat is the effective Bot, not a roster member.
	for _, member := range binding.Members {
		if member.BotID == "captain" {
			t.Fatal("captain appears in the member roster")
		}
	}
}

func TestLoadTeamBotRefusesBrokenRosters(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "captain", "Captain", false, []string{"bash"}, "")
	fixture.addBot(t, "archived", "Archived", true, []string{"bash"}, "")
	fixture.addTeam(t, "missing-member", "mission", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "ghost", Role: botteam.RosterRoleMember},
	)
	fixture.addTeam(t, "archived-member", "mission", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "archived", Role: botteam.RosterRoleMember},
	)
	archivedTeam := fixture.addTeam(t, "archived-team", "mission", true,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
	)
	if archivedTeam.Archived != true {
		t.Fatal("fixture team not archived")
	}
	for _, tc := range []struct {
		selection string
		want      string
	}{
		{`{"teamBotId":"missing-member"}`, "does not exist"},
		{`{"teamBotId":"archived-member"}`, "is archived"},
		{`{"teamBotId":"archived-team"}`, "is archived"},
	} {
		_, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant, json.RawMessage(tc.selection))
		if !errors.Is(err, ErrBindingMissing) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.selection, err, tc.want)
		}
	}
}

func TestLoadSessionBindingUsesOwnershipAndFallsBack(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "owner", "Owner", false, []string{"bash"}, "own")
	fixture.addBot(t, "member", "Member", false, []string{"read"}, "member")
	sessionID := uuid.New()
	fixture.ownSession(sessionID, "owner", "")
	ctx := context.Background()

	// No selection: the session's Bot answers.
	binding, err := LoadSessionBinding(ctx, fixture.reader, fixture.tenant, sessionID, nil)
	if err != nil || binding.Bot.ID != "owner" {
		t.Fatalf("fallback binding = %+v err=%v", binding, err)
	}
	// A member selection changes the surface, never the ownership.
	binding, err = LoadSessionBinding(ctx, fixture.reader, fixture.tenant, sessionID, json.RawMessage(`{"botId":"member"}`))
	if err != nil || binding.Bot.ID != "member" {
		t.Fatalf("member binding = %+v err=%v", binding, err)
	}
	ownership, err := fixture.reader.GetSessionOwnership(ctx, fixture.tenant, sessionID)
	if err != nil || ownership.BotID != "owner" {
		t.Fatalf("ownership moved: %+v err=%v", ownership, err)
	}
}

func TestLoadSessionBindingRefusesUnownedAndMissingSessions(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "owner", "Owner", false, nil, "")
	unowned := uuid.New()
	fixture.reader.ownership[unowned] = store.SessionOwnership{TenantID: fixture.tenant, SessionID: unowned, AccountID: fixture.account}
	if _, err := LoadSessionBinding(context.Background(), fixture.reader, fixture.tenant, unowned,
		json.RawMessage(`{"botId":"owner"}`)); !errors.Is(err, ErrBindingMissing) || !strings.Contains(err.Error(), "not owned by a bot") {
		t.Fatalf("unowned session err = %v", err)
	}
	if _, err := LoadSessionBinding(context.Background(), fixture.reader, fixture.tenant, uuid.New(), nil); !errors.Is(err, ErrBindingMissing) {
		t.Fatalf("missing session err = %v", err)
	}
}

func TestBindingResolverBuildsTheRunSurface(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "captain", "Captain", false, []string{"bash"}, "Lead.")
	fixture.addBot(t, "member", "Member", false, []string{"read"}, "Work.")
	fixture.addTeam(t, "team", "Ship it.", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "member", Role: botteam.RosterRoleMember},
	)
	sessionID := uuid.New()
	fixture.ownSession(sessionID, "captain", "team")
	resolver := &bindingResolver{reader: fixture.reader, tenantID: fixture.tenant}
	surface, err := resolver.ResolveBinding(context.Background(),
		kernel.Scope{TenantID: fixture.tenant, SessionID: sessionID}, nil)
	if err != nil {
		t.Fatalf("ResolveBinding: %v", err)
	}
	if surface.AgentID != "captain" || surface.TeamID != "team" || !surface.TeamMode {
		t.Fatalf("surface = %+v", surface)
	}
	if surface.Mission != "Ship it." {
		t.Fatalf("mission = %q", surface.Mission)
	}
	if surface.Prompt != "You review drafts.\n\nLead." {
		t.Fatalf("prompt = %q", surface.Prompt)
	}
	if surface.ToolIDs == nil || !surface.ToolIDs["bash"] {
		t.Fatalf("tools = %+v", surface.ToolIDs)
	}
	if len(surface.Members) != 1 || surface.Members[0].BotID != "member" || surface.Members[0].Label != "Member" {
		t.Fatalf("members = %+v", surface.Members)
	}
	if surface.DefaultModel == nil || surface.DefaultModel.ProviderID != "magpie" {
		t.Fatalf("default model = %+v", surface.DefaultModel)
	}
}

func TestBindingResolverRefusesAnUnownedSession(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "owner", "Owner", false, nil, "")
	sessionID := uuid.New()
	resolver := &bindingResolver{reader: fixture.reader, tenantID: fixture.tenant}
	if _, err := resolver.ResolveBinding(context.Background(),
		kernel.Scope{TenantID: fixture.tenant, SessionID: sessionID}, json.RawMessage(`{"botId":"owner"}`)); !errors.Is(err, ErrBindingMissing) {
		t.Fatalf("unowned session resolved: %v", err)
	}
}

// TestBindingRereadsTheCurrentDocuments pins the "edit applies to the next run"
// rule: the resolver reads Bot/Profile/Role per attempt, so a Harness or Role
// edit is visible on the next load without a restart (an attempt in flight keeps
// what it resolved).
func TestBindingRereadsTheCurrentDocuments(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "support-1", "Support One", false, []string{"bash"}, "old instruction")
	ctx := context.Background()
	first, err := LoadBinding(ctx, fixture.reader, fixture.tenant, json.RawMessage(`{"botId":"support-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.PromptText(), "old instruction") || !first.ToolIDs()["bash"] {
		t.Fatalf("first binding = %+v", first)
	}

	// Edit the Role instruction and the Bot Harness/default model.
	role := fixture.reader.roles[fixture.role.ID]
	role.Instruction = "new role instruction"
	fixture.reader.roles[role.ID] = role
	model, _ := json.Marshal(botteam.ModelRef{ProviderID: "other", ModelID: "m2"})
	harness, _ := json.Marshal(botteam.Harness{Tools: []string{"read"}})
	record := fixture.reader.bots["support-1"]
	record.DefaultModel = model
	record.Harness = harness
	fixture.reader.bots["support-1"] = record

	second, err := LoadBinding(ctx, fixture.reader, fixture.tenant, json.RawMessage(`{"botId":"support-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(second.PromptText(), "new role instruction") || strings.Contains(second.PromptText(), "old instruction") {
		t.Fatalf("second prompt = %q", second.PromptText())
	}
	if second.ToolIDs()["bash"] || !second.ToolIDs()["read"] || len(second.ToolIDs()) != 1 {
		t.Fatalf("second tools = %+v", second.ToolIDs())
	}
	if got := second.effectiveDefaultModel(); got.ModelID != "m2" {
		t.Fatalf("second model = %+v", got)
	}
}

// TestLoadBotBindingCarriesDefaultReasoning pins the Bot default thinking level
// on the run-path surface: LoadBinding reads it from the row and the selection
// merge applies it to an input that named none.
func TestLoadBotBindingCarriesDefaultReasoning(t *testing.T) {
	fixture := newBindingFixture(t)
	record := fixture.addBot(t, "support-1", "Support One", false, nil, "Answer support.")
	record.DefaultReasoning = "high"
	fixture.reader.bots[record.ID] = record
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"botId":"support-1"}`))
	if err != nil {
		t.Fatalf("LoadBinding: %v", err)
	}
	if binding.Bot.DefaultReasoning != botteam.ReasoningHigh {
		t.Fatalf("binding default reasoning = %q, want high", binding.Bot.DefaultReasoning)
	}
	merged := agent.MergeSelectionDefaults(json.RawMessage(`{"botId":"support-1"}`),
		commandModelBinding(binding.effectiveDefaultModel(), binding.Bot.DefaultReasoning))
	var fact struct {
		ProviderID     string `json:"providerId"`
		ModelID        string `json:"modelId"`
		ReasoningLevel string `json:"reasoningLevel"`
	}
	if err := json.Unmarshal(merged, &fact); err != nil {
		t.Fatalf("merged fact: %v", err)
	}
	if fact.ProviderID != "magpie" || fact.ReasoningLevel != "high" || fact.ModelID == "" {
		t.Fatalf("merged fact = %+v, want the Bot model with reasoning high", fact)
	}
	// An explicit input level still wins over the Bot default.
	merged = agent.MergeSelectionDefaults(
		json.RawMessage(`{"botId":"support-1","reasoningLevel":"low"}`),
		commandModelBinding(binding.effectiveDefaultModel(), binding.Bot.DefaultReasoning))
	if err := json.Unmarshal(merged, &fact); err != nil {
		t.Fatalf("merged fact with input level: %v", err)
	}
	if fact.ReasoningLevel != "low" {
		t.Fatalf("input level lost: %s", merged)
	}
}

// TestReasoningVocabularyMatchesAgentcore keeps the domain's closed vocabulary
// and the runtime's thinking-level constants from drifting apart. The domain
// deliberately does not import the runtime, so this is the one place the two
// lists meet.
func TestReasoningVocabularyMatchesAgentcore(t *testing.T) {
	want := []agentcore.ThinkingLevel{
		agentcore.ThinkingOff, agentcore.ThinkingMinimal, agentcore.ThinkingLow,
		agentcore.ThinkingMedium, agentcore.ThinkingHigh, agentcore.ThinkingXHigh,
		agentcore.ThinkingMax,
	}
	got := botteam.KnownReasoningLevels()
	if len(got) != len(want) {
		t.Fatalf("botteam levels = %v, agentcore levels = %v", got, want)
	}
	for index, level := range want {
		if string(got[index]) != string(level) {
			t.Fatalf("level[%d] = %q, want %q", index, got[index], level)
		}
	}
}

// TestBindingCarriesBotMediaSelection pins the PR2 injection point: the Bot's
// stored media document reaches the run surface as-is. A historical half
// reference is not re-validated here; the media tool fails closed at call time
// (issue jixoai/keel#133 PR2).
func TestBindingCarriesBotMediaSelection(t *testing.T) {
	fixture := newBindingFixture(t)
	record := fixture.addBot(t, "media-bot", "Media Bot", false, []string{"image_generate"}, "")
	record.MediaModels = json.RawMessage(`{
	  "image": {"providerId": "img-bot", "modelId": "img-bot-1"},
	  "video": {"providerId": "vid-bot", "modelId": "vid-bot-1"}
	}`)
	fixture.reader.bots[record.ID] = record
	sessionID := uuid.New()
	fixture.ownSession(sessionID, record.ID, "")

	surface, err := (&bindingResolver{reader: fixture.reader, tenantID: fixture.tenant}).ResolveBinding(
		context.Background(), kernel.Scope{TenantID: fixture.tenant, SessionID: sessionID}, nil)
	if err != nil {
		t.Fatalf("ResolveBinding: %v", err)
	}
	if surface.Media.Image.ProviderID != "img-bot" || surface.Media.Image.ModelID != "img-bot-1" ||
		surface.Media.Video.ProviderID != "vid-bot" || surface.Media.Video.ModelID != "vid-bot-1" {
		t.Fatalf("surface media = %+v", surface.Media)
	}
}

func TestBindingCarriesStoredHalfMediaReference(t *testing.T) {
	fixture := newBindingFixture(t)
	record := fixture.addBot(t, "half-media-bot", "Half Media Bot", false, []string{"image_generate"}, "")
	record.MediaModels = json.RawMessage(`{"image": {"providerId": "img-bot"}}`)
	fixture.reader.bots[record.ID] = record
	sessionID := uuid.New()
	fixture.ownSession(sessionID, record.ID, "")

	surface, err := (&bindingResolver{reader: fixture.reader, tenantID: fixture.tenant}).ResolveBinding(
		context.Background(), kernel.Scope{TenantID: fixture.tenant, SessionID: sessionID}, nil)
	if err != nil {
		t.Fatalf("a stored half media reference must not fail the attempt binding: %v", err)
	}
	if surface.Media.Image.ProviderID != "img-bot" || surface.Media.Image.ModelID != "" {
		t.Fatalf("surface media = %+v, want the half reference carried unchanged", surface.Media)
	}
}

func TestBindingRefusesStoredNonObjectMediaDocument(t *testing.T) {
	for _, raw := range []string{"null", `[{"providerId":"img"}]`, `"img-bot"`} {
		fixture := newBindingFixture(t)
		record := fixture.addBot(t, "bad-media-bot", "Bad Media Bot", false, nil, "")
		record.MediaModels = json.RawMessage(raw)
		fixture.reader.bots[record.ID] = record
		if _, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
			json.RawMessage(`{"botId":"bad-media-bot"}`)); err == nil {
			t.Fatalf("media document %s was accepted; a non-object document must not be read as unset", raw)
		}
	}
}

func TestResolveBindingFailsOnEffectiveBotMediaDocument(t *testing.T) {
	fixture := newBindingFixture(t)
	record := fixture.addBot(t, "bad-media-bot", "Bad Media Bot", false, nil, "")
	record.MediaModels = json.RawMessage(`null`)
	fixture.reader.bots[record.ID] = record
	sessionID := uuid.New()
	fixture.ownSession(sessionID, record.ID, "")
	_, err := (&bindingResolver{reader: fixture.reader, tenantID: fixture.tenant}).ResolveBinding(
		context.Background(), kernel.Scope{TenantID: fixture.tenant, SessionID: sessionID}, nil)
	if err == nil {
		t.Fatal("an effective Bot with a non-object media document must fail the attempt binding")
	}
	if !strings.Contains(err.Error(), "media models must be an object") {
		t.Fatalf("err = %v", err)
	}
}

func TestTeamBindingIgnoresMemberMediaDocument(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "captain", "Captain", false, []string{"bash"}, "Lead.")
	member := fixture.addBot(t, "member", "Member", false, []string{"read"}, "")
	member.MediaModels = json.RawMessage(`null`)
	fixture.reader.bots[member.ID] = member
	fixture.addTeam(t, "team", "Resolve tickets.", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: member.ID, Role: botteam.RosterRoleMember},
	)
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"teamBotId":"team"}`))
	if err != nil {
		t.Fatalf("a roster member's media document must not fail the team binding: %v", err)
	}
	if binding.Bot.ID != "captain" {
		t.Fatalf("captain = %q", binding.Bot.ID)
	}
}

// captainTestCatalog is the catalog-aware gate the hosting process wires.
func captainTestCatalog(views ...modelcfg.ModelView) CaptainValidator {
	return func(bot botteam.Bot) error {
		return captain.Validate(bot, &captain.Catalog{Views: views})
	}
}

func demoCaptainModels() []modelcfg.ModelView {
	levels := modelcfg.OptionSpecs{ReasoningLevel: modelcfg.EnumSpec{Values: []string{"off", "low", "high"}}}
	return []modelcfg.ModelView{
		{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM, ProviderType: modelcfg.ProviderTypeLLM, Enabled: true, Executable: true, Options: levels},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelDecision, ProviderType: modelcfg.ProviderTypeDecision, Enabled: true, Executable: true, Options: levels},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelRealtime, ProviderType: modelcfg.ProviderTypeRealtime, Enabled: true, Executable: true, Options: levels},
	}
}

// P1-3: a team selection cannot resolve a non-text captain even when the
// roster write gate was bypassed (a hand-edited/legacy row).
func TestTeamBindingRefusesNonTextCaptain(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBotWith(t, "captain", "Captain", false, "realtime",
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelRealtime}, "", []string{"bash"}, "Lead.")
	fixture.addTeam(t, "team", "Resolve tickets.", false,
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
	)
	_, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"teamBotId":"team"}`))
	if !botteam.HasCode(err, botteam.CodeCaptainRequiresTextModel) {
		t.Fatalf("err = %v, want %s", err, botteam.CodeCaptainRequiresTextModel)
	}
}

// P1-1/P1-3: the Bot label says text, but the default model is a decision or
// realtime family model. The catalog-aware binding gate refuses it.
func TestTeamBindingRefusesNonLLMCaptainModel(t *testing.T) {
	for _, modelID := range []string{demo.ModelDecision, demo.ModelRealtime} {
		t.Run(modelID, func(t *testing.T) {
			fixture := newBindingFixture(t)
			fixture.addBotWith(t, "captain", "Captain", false, "text",
				botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: modelID}, "off", []string{"bash"}, "Lead.")
			fixture.addTeam(t, "team", "Resolve tickets.", false,
				botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
			)
			_, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
				json.RawMessage(`{"teamBotId":"team"}`), captainTestCatalog(demoCaptainModels()...))
			if !botteam.HasCode(err, botteam.CodeCaptainRequiresTextModel) {
				t.Fatalf("err = %v, want %s", err, botteam.CodeCaptainRequiresTextModel)
			}
		})
	}
}

// P1-3: the session-aware branch validates the session OWNER as captain, not
// the roster's first captain. An explicit member selection stays a delegation.
func TestSessionBindingValidatesOwnerCaptain(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBotWith(t, "owner", "Owner", false, "text",
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelDecision}, "off", []string{"bash"}, "Lead.")
	fixture.addBotWith(t, "member", "Member", false, "text",
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM}, "off", []string{"read"}, "Work.")
	fixture.addTeam(t, "team", "Resolve tickets.", false,
		botteam.RosterEntry{BotID: "owner", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "member", Role: botteam.RosterRoleMember},
	)
	sessionID := uuid.New()
	fixture.ownSession(sessionID, "owner", "team")

	_, err := LoadSessionBinding(context.Background(), fixture.reader, fixture.tenant, sessionID, nil,
		captainTestCatalog(demoCaptainModels()...))
	if !botteam.HasCode(err, botteam.CodeCaptainRequiresTextModel) {
		t.Fatalf("owner captain err = %v, want %s", err, botteam.CodeCaptainRequiresTextModel)
	}

	binding, err := LoadSessionBinding(context.Background(), fixture.reader, fixture.tenant, sessionID,
		json.RawMessage(`{"botId":"member"}`), captainTestCatalog(demoCaptainModels()...))
	if err != nil {
		t.Fatalf("member delegation rejected: %v", err)
	}
	if binding.Bot.ID != "member" {
		t.Fatalf("delegated bot = %q, want member", binding.Bot.ID)
	}
}

func TestCheckTeamMemberSpawnScopesToRoster(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBot(t, "captain", "Captain", false, []string{"bash"}, "Lead.")
	fixture.addBot(t, "member", "Member", false, []string{"read"}, "Work.")
	fixture.addBot(t, "second-captain", "Second", false, []string{"read"}, "Help.")
	fixture.addBot(t, "outsider", "Outsider", false, []string{"read"}, "Other team.")
	fixture.addTeam(t, "team", "Resolve tickets.", false,
		botteam.RosterEntry{BotID: "member", Role: botteam.RosterRoleMember},
		botteam.RosterEntry{BotID: "captain", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "second-captain", Role: botteam.RosterRoleCaptain},
	)
	runtime := &Runtime{cfg: Config{Bindings: BindingsOptions{Reader: fixture.reader, TenantID: fixture.tenant}}}
	ctx := context.Background()
	session := uuid.New()
	fixture.ownSession(session, "captain", "team")

	// A non-captain member is a tool the captain may call.
	if err := runtime.CheckTeamMemberSpawn(ctx, fixture.tenant, session, "member"); err != nil {
		t.Fatalf("member spawn refused: %v", err)
	}
	// A later captain is an ordinary member tool (roster order chooses the
	// active captain, and only that one is excluded).
	if err := runtime.CheckTeamMemberSpawn(ctx, fixture.tenant, session, "second-captain"); err != nil {
		t.Fatalf("later captain spawn refused: %v", err)
	}
	// The active captain is not its own tool.
	err := runtime.CheckTeamMemberSpawn(ctx, fixture.tenant, session, "captain")
	var scopeErr *TeamMemberScopeError
	if !errors.As(err, &scopeErr) {
		t.Fatalf("active captain err = %v, want TeamMemberScopeError", err)
	}
	if scopeErr.TeamBotID != "team" || scopeErr.BotID != "captain" || scopeErr.ActiveCaptainID != "captain" {
		t.Fatalf("scope error = %+v", scopeErr)
	}
	// A Bot outside the roster is not a member tool, even when bot.invoke would
	// allow it (the permission gate runs separately).
	err = runtime.CheckTeamMemberSpawn(ctx, fixture.tenant, session, "outsider")
	if !errors.As(err, &scopeErr) || scopeErr.BotID != "outsider" {
		t.Fatalf("outsider err = %v, want TeamMemberScopeError", err)
	}

	// A standard (non-team) session keeps the previous sub-agent behavior.
	standard := uuid.New()
	fixture.ownSession(standard, "captain", "")
	if err := runtime.CheckTeamMemberSpawn(ctx, fixture.tenant, standard, "outsider"); err != nil {
		t.Fatalf("standard session spawn refused: %v", err)
	}
}

// P2-1/P2-4: the first captain is active and gets the no-thinking default; a
// later captain seat is a member tool and is not judged or applied.
func TestTeamBindingAppliesCaptainDefaultsToFirstCaptainOnly(t *testing.T) {
	fixture := newBindingFixture(t)
	fixture.addBotWith(t, "active", "Active", false, "text",
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM}, "", []string{"bash"}, "Lead.")
	fixture.addBotWith(t, "second", "Second", false, "realtime",
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelRealtime}, "", []string{"read"}, "Help.")
	fixture.addTeam(t, "team", "Resolve tickets.", false,
		botteam.RosterEntry{BotID: "active", Role: botteam.RosterRoleCaptain},
		botteam.RosterEntry{BotID: "second", Role: botteam.RosterRoleCaptain},
	)
	binding, err := LoadBinding(context.Background(), fixture.reader, fixture.tenant,
		json.RawMessage(`{"teamBotId":"team"}`), captainTestCatalog(demoCaptainModels()...))
	if err != nil {
		t.Fatalf("first captain with a later non-text captain seat: %v", err)
	}
	if binding.Bot.ID != "active" || binding.Bot.DefaultReasoning != botteam.ReasoningOff {
		t.Fatalf("active captain = %+v, want active with off", binding.Bot)
	}
	if len(binding.Members) != 1 || binding.Members[0].BotID != "second" {
		t.Fatalf("members = %+v, want the second captain as a member", binding.Members)
	}
}

// TestCommandModelBindingTreatsPlaceholderAsNoBinding pins the runtime-path
// fallback of issue #714: the zero-config fake/fake placeholder is "no model
// binding", so a run without its own selection falls through to the tenant
// default; a real unknown provider on the other hand stays a complete binding
// and is refused by the resolver (fail-closed).
func TestCommandModelBindingTreatsPlaceholderAsNoBinding(t *testing.T) {
	if got := commandModelBinding(botteam.ModelRef{ProviderID: "fake", ModelID: "fake"}, ""); got != nil {
		t.Fatalf("placeholder binding = %+v, want nil (no binding)", got)
	}
	if got := commandModelBinding(botteam.ModelRef{ProviderID: "FAKE", ModelID: " fake "}, ""); got != nil {
		t.Fatalf("placeholder variant binding = %+v, want nil", got)
	}
	unknown := commandModelBinding(botteam.ModelRef{ProviderID: "unknown-provider", ModelID: "m"}, "")
	if unknown == nil || unknown.ProviderID != "unknown-provider" || unknown.ModelID != "m" {
		t.Fatalf("unknown-provider binding = %+v, want a complete binding (fail-closed)", unknown)
	}
}

// TestPlaceholderBotFallsBackToTenantDefaultAndRealUnknownFails pins the
// end-to-end rule over the runtime's validation and model service: a seeded
// Owner Bot with the fake/fake placeholder resolves the tenant default instead
// of failing, while a real unknown model selection still fails.
func TestPlaceholderBotFallsBackToTenantDefaultAndRealUnknownFails(t *testing.T) {
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })

	service := rt.Models()
	if service == nil {
		t.Fatal("model service missing")
	}
	// The placeholder binding contributes nothing, so the tenant default applies.
	merged := agent.MergeSelectionDefaults(nil, commandModelBinding(botteam.ModelRef{ProviderID: "fake", ModelID: "fake"}, ""))
	if merged != nil {
		t.Fatalf("placeholder merge = %s, want nil so the tenant default applies", merged)
	}
	if _, err := service.Resolve(context.Background(), kernel.Scope{}, merged); err != nil {
		t.Fatalf("tenant default resolve failed: %v", err)
	}
	// A real unknown provider is a complete selection and stays fail-closed.
	if _, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"unknown-provider","modelId":"m"}`)); err == nil {
		t.Fatal("a real unknown provider must still fail closed")
	}
}
