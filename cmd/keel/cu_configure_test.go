package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// fakeDesk is an in-memory Desk CU API. It is deliberately honest about the
// contract: revision CAS, ensure no-op, per-profile deterministic keys, error
// envelopes and concurrent-edit simulation.
type fakeDesk struct {
	mu          sync.Mutex
	revision    int64
	defaultP    deskcu.Profile
	apps        map[string]deskcu.Profile
	examples    []deskcu.Example
	healthErr   error
	profilesErr error
	failOn      map[string]error
	conflicts   map[string]int
	afterPut    func(*fakeDesk)
	puts        []deskcu.PutProfileRequest
	deletes     []string
}

func newFakeDesk() *fakeDesk {
	return &fakeDesk{
		revision: 3,
		defaultP: deskcu.Profile{
			Observe: []string{"pixel"},
			Act:     []string{"desk_input"},
			Version: 1, UpdatedAt: 1, UpdatedBy: "system",
		},
		apps: map[string]deskcu.Profile{
			"wechat": {
				ID: "wechat", Match: json.RawMessage(`{"exe":"WeChat.exe"}`),
				Observe: []string{"pixel"}, Act: []string{"desk_input", "desk_macro"},
				Version: 1, UpdatedAt: 1, UpdatedBy: "system",
			},
		},
		examples: []deskcu.Example{
			{ID: "wechat", Profile: deskcu.Profile{
				ID: "wechat", Match: json.RawMessage(`{"exe":"WeChat.exe"}`),
				Observe: []string{"pixel"}, Act: []string{"desk_input", "desk_macro"},
			}},
			{ID: "browser", Profile: deskcu.Profile{
				ID: "browser", Match: json.RawMessage(`{"exe":["chrome.exe","msedge.exe"]}`),
				Observe: []string{"cdp"}, Act: []string{"desk_input", "desk_macro"},
			}},
			{ID: "notepad-uia", Profile: deskcu.Profile{
				ID: "notepad-uia", Match: json.RawMessage(`{"exe":"notepad.exe"}`),
				Observe: []string{"uia"}, Act: []string{"uia_pattern", "desk_input"},
			}},
		},
		failOn:    map[string]error{},
		conflicts: map[string]int{},
	}
}

func (f *fakeDesk) Health(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.healthErr
}

func (f *fakeDesk) Profiles(context.Context) (deskcu.Document, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.profilesErr != nil {
		return deskcu.Document{}, f.profilesErr
	}
	apps := make([]deskcu.Profile, 0, len(f.apps))
	for _, profile := range f.apps {
		apps = append(apps, profile)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].ID < apps[j].ID })
	return deskcu.Document{SchemaVersion: 1, Revision: f.revision, Default: f.defaultP, Apps: apps}, nil
}

func (f *fakeDesk) Examples(context.Context) ([]deskcu.Example, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]deskcu.Example(nil), f.examples...), nil
}

func (f *fakeDesk) PutProfile(_ context.Context, id string, request deskcu.PutProfileRequest) (deskcu.PutProfileResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.healthErr != nil {
		return deskcu.PutProfileResult{}, f.healthErr
	}
	if err := f.failOn[id]; err != nil {
		return deskcu.PutProfileResult{}, err
	}
	if remaining := f.conflicts[id]; remaining > 0 {
		f.conflicts[id] = remaining - 1
		return deskcu.PutProfileResult{}, &deskcu.APIError{
			Code: "revision_conflict", Status: 409,
			Details: map[string]any{"actual_revision": float64(f.revision)},
		}
	}
	if request.ExpectedRevision != 0 && request.ExpectedRevision != f.revision {
		return deskcu.PutProfileResult{}, &deskcu.APIError{
			Code: "revision_conflict", Status: 409,
			Details: map[string]any{"actual_revision": float64(f.revision)},
		}
	}
	var current deskcu.Profile
	var found bool
	if id == "default" {
		current, found = f.defaultP, true
	} else {
		current, found = f.apps[id]
	}
	if strings.EqualFold(request.Mode, "ensure") && found && deskcu.SemanticEqual(current, request.Profile) {
		f.puts = append(f.puts, request)
		return deskcu.PutProfileResult{Changed: false, Revision: f.revision, Profile: current}, nil
	}
	next := request.Profile
	next.Version = f.nextVersion() + 1
	next.UpdatedAt = f.revision + 1
	next.UpdatedBy = request.UpdatedBy
	if id == "default" {
		next.ID = ""
		next.Match = nil
		f.defaultP = next
	} else {
		next.ID = id
		f.apps[id] = next
	}
	f.revision++
	f.puts = append(f.puts, request)
	if f.afterPut != nil && id == "default" {
		f.afterPut(f)
	}
	return deskcu.PutProfileResult{Changed: true, Revision: f.revision, Profile: next}, nil
}

func (f *fakeDesk) DeleteProfile(_ context.Context, id string, request deskcu.DeleteProfileRequest) (deskcu.DeleteProfileResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.healthErr != nil {
		return deskcu.DeleteProfileResult{}, f.healthErr
	}
	if request.ExpectedRevision != 0 && request.ExpectedRevision != f.revision {
		return deskcu.DeleteProfileResult{}, &deskcu.APIError{
			Code: "revision_conflict", Status: 409,
			Details: map[string]any{"actual_revision": float64(f.revision)},
		}
	}
	if _, ok := f.apps[id]; !ok {
		return deskcu.DeleteProfileResult{}, &deskcu.APIError{Code: "profile_not_found", Status: 404}
	}
	delete(f.apps, id)
	f.revision++
	f.deletes = append(f.deletes, id)
	return deskcu.DeleteProfileResult{Revision: f.revision}, nil
}

func (f *fakeDesk) nextVersion() int64 {
	max := f.defaultP.Version
	for _, profile := range f.apps {
		if profile.Version > max {
			max = profile.Version
		}
	}
	return max
}

func (f *fakeDesk) putKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.puts))
	for _, put := range f.puts {
		keys = append(keys, put.IdempotencyKey)
	}
	return keys
}

func cuFixtureModelViews() []modelcfg.ModelView {
	levels := modelcfg.OptionSpecs{ReasoningLevel: modelcfg.EnumSpec{Values: []string{"off", "low", "high"}}}
	return []modelcfg.ModelView{
		{ProviderID: "fixture", ModelID: "fixture-model", ProviderType: modelcfg.ProviderTypeLLM, Enabled: true, Executable: true, Options: levels},
		{ProviderID: "local", ModelID: "local-tts", ProviderType: modelcfg.ProviderTypeTTS, Enabled: true, Executable: true},
		{ProviderID: "local", ModelID: "local-stt", ProviderType: modelcfg.ProviderTypeSTT, Enabled: true, Executable: true},
	}
}

// configureCUWithFake runs the action against the SQLite fixture and a fake
// Desk that is fully paired.
func configureCUWithFake(t *testing.T, body string) (*ownerToolBackend, context.Context, uuid.UUID, *fakeDesk, map[string]any) {
	t.Helper()
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	document := ownerResultDocument(t, result)
	return backend, ctx, tenant, fake, document
}

func ownerResultDocument(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	document, _ := result.StructuredContent.(map[string]any)
	if document == nil {
		t.Fatalf("result has no structured document")
	}
	return document
}

func TestConfigureCUInitializesKeelAndDeskIdempotently(t *testing.T) {
	backend, ctx, tenant, fake, document := configureCUWithFake(t,
		`{"action":"configure_cu","runId":"run-a"}`)
	if document["error"] != nil {
		t.Fatalf("configure_cu failed: %+v", document)
	}
	if document["runId"] != "run-a" {
		t.Fatalf("runId = %v", document["runId"])
	}
	changed, _ := document["changed"].([]string)
	if !containsString(changed, "keel.team.created") || !containsString(changed, "desk.profile.default") {
		t.Fatalf("changed = %v", changed)
	}
	if _, err := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID); err != nil {
		t.Fatalf("default team missing: %v", err)
	}
	if fake.revision <= 3 {
		t.Fatalf("default profile was not written, revision = %d", fake.revision)
	}
	keys := fake.putKeys()
	if len(keys) != 1 || !strings.HasPrefix(keys[0], "configure_cu:run-a:default:3:r0") {
		t.Fatalf("desk idempotency keys = %v", keys)
	}
	assertConfigurationAudit(t, backend, ctx, tenant)

	// A second run with the same runId and unchanged state is a no-op: no new
	// Desk revision, no new team revision, and no extra PUT.
	teamBefore, _ := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID)
	revisionBefore := fake.revision
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","runId":"run-a"}`))
	if err != nil {
		t.Fatal(err)
	}
	again := ownerResultDocument(t, result)
	if again["error"] != nil {
		t.Fatalf("repeat configure_cu failed: %+v", again)
	}
	if changed, _ := again["changed"].([]string); len(changed) != 0 {
		t.Fatalf("repeat changed = %v, want none", changed)
	}
	if fake.revision != revisionBefore {
		t.Fatalf("repeat advanced Desk revision %d -> %d", revisionBefore, fake.revision)
	}
	if len(fake.putKeys()) != len(keys) {
		t.Fatalf("repeat issued a new Profile PUT: %v", fake.putKeys())
	}
	teamAfter, err := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID)
	if err != nil {
		t.Fatal(err)
	}
	if teamAfter.Revision != teamBefore.Revision {
		t.Fatalf("repeat resealed team %d -> %d", teamBefore.Revision, teamAfter.Revision)
	}
}

func TestConfigureCUSameRunIDReadsCurrentState(t *testing.T) {
	backend, ctx, _, fake, document := configureCUWithFake(t,
		`{"action":"configure_cu","runId":"run-rerun"}`)
	if document["error"] != nil {
		t.Fatalf("first run failed: %+v", document)
	}
	keysBefore := len(fake.putKeys())
	// A concurrent user changes the default profile. A same-runId repeat must
	// read the current document and write with the new revision-bearing key,
	// never replay a cached success.
	fake.mu.Lock()
	fake.defaultP.Observe = []string{"cdp"}
	fake.defaultP.Version++
	fake.revision++
	fake.mu.Unlock()
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","runId":"run-rerun"}`))
	if err != nil {
		t.Fatal(err)
	}
	again := ownerResultDocument(t, result)
	if again["error"] != nil {
		t.Fatalf("rerun failed: %+v", again)
	}
	if changed, _ := again["changed"].([]string); !containsString(changed, "desk.profile.default") {
		t.Fatalf("rerun did not converge the changed default: %v", changed)
	}
	keys := fake.putKeys()
	if len(keys) != keysBefore+1 {
		t.Fatalf("rerun keys = %v", keys)
	}
	last := keys[len(keys)-1]
	if !strings.HasPrefix(last, "configure_cu:run-rerun:default:") {
		t.Fatalf("rerun key = %s", last)
	}
	if !strings.Contains(last, ":r0") {
		t.Fatalf("rerun key does not start a fresh attempt: %s", last)
	}
}

func TestConfigureCUDeskUnavailableDoesNotWriteKeel(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	fake.healthErr = &deskcu.APIError{Code: "desk_unavailable", Message: "connection refused"}
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu","runId":"run-down"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["status"] != "desk_unavailable" {
		t.Fatalf("status = %v, want desk_unavailable", problem["status"])
	}
	if _, err := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Desk failure wrote a team: %v", err)
	}
	if len(fake.putKeys()) != 0 {
		t.Fatalf("Desk failure issued a PUT: %v", fake.putKeys())
	}
}

func TestConfigureCUDeskAuthMissingIsReadable(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	fake.profilesErr = &deskcu.APIError{Code: "unauthenticated", Status: 401, Message: "missing token"}
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["status"] != "desk_auth_missing" {
		t.Fatalf("status = %v, want desk_auth_missing", problem["status"])
	}
	if hint := ownerString(t, problem, "hint"); !strings.Contains(hint, "pair") {
		t.Fatalf("hint is not actionable: %q", hint)
	}
}

func TestConfigureCUDeskClientFactoryMissingTokenFailsClosed(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return nil, deskcu.ErrAuthMissing }
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["status"] != "desk_unavailable" {
		// Factory errors are not Desk API errors; the readable message still
		// names the pairing repair.
		if problem["status"] != "desk_auth_missing" {
			t.Fatalf("status = %v", problem["status"])
		}
	}
}

func TestConfigureCUConflictRetryAndKeys(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	fake.defaultP = deskcu.Profile{Observe: []string{"uia"}, Act: []string{"desk_input"}, Version: 1}
	fake.conflicts["default"] = 2
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu","runId":"run-conflict"}`))
	if err != nil {
		t.Fatal(err)
	}
	document := ownerResultDocument(t, result)
	if document["error"] != nil {
		t.Fatalf("conflict retry failed: %+v", document)
	}
	keys := fake.putKeys()
	found := false
	for _, key := range keys {
		if strings.Contains(key, ":default:") && strings.HasSuffix(key, ":r2") {
			found = true
		}
	}
	if !found {
		t.Fatalf("retry keys do not carry the recomputed revision/attempt: %v", keys)
	}
}

func TestConfigureCUCompensatesDeskBeforeKeelOnPartialFailure(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	// Start from a non-baseline default so configure_cu actually writes it.
	fake.defaultP = deskcu.Profile{Observe: []string{"uia"}, Act: []string{"desk_input"}, Version: 7}
	fake.failOn["browser"] = &deskcu.APIError{Code: "permission_denied", Status: 403, Message: "scope missing"}
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","runId":"run-comp","deskProfiles":["default","browser"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["status"] != "desk_permission_denied" {
		t.Fatalf("status = %v, want desk_permission_denied", problem["status"])
	}
	compensation, _ := problem["compensation"].([]any)
	if len(compensation) != 1 {
		t.Fatalf("compensation = %+v, want one entry", compensation)
	}
	entry, _ := compensation[0].(map[string]any)
	if entry["profileId"] != "default" || entry["outcome"] != "restored" {
		t.Fatalf("compensation entry = %+v", entry)
	}
	// The default profile is back to its previous content as a NEW version.
	if !containsString(fake.defaultP.Observe, "uia") {
		t.Fatalf("default profile was not restored: %+v", fake.defaultP)
	}
	if fake.defaultP.Version <= 7 {
		t.Fatalf("restore reused the old version: %d", fake.defaultP.Version)
	}
	// The Keel team created before the Desk failure was rolled back (archived).
	team, err := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID)
	if err != nil {
		t.Fatal(err)
	}
	if !team.Archived {
		t.Fatalf("Keel team was not rolled back: archived=%v", team.Archived)
	}
	// Audit order: Desk compensation is recorded before the Keel rollback.
	assertAuditOrder(t, backend, ctx, tenant,
		"desk.profile.default.compensation", "keel.team")
}

func TestConfigureCUCompensationDeletesProfileCreatedThisRun(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	delete(fake.apps, "wechat")
	fake.failOn["notepad-uia"] = &deskcu.APIError{Code: "permission_denied", Status: 403, Message: "scope missing"}
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","runId":"run-del","deskProfiles":["wechat","notepad-uia"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	compensation, _ := problem["compensation"].([]any)
	if len(compensation) != 1 {
		t.Fatalf("compensation = %+v", compensation)
	}
	entry, _ := compensation[0].(map[string]any)
	if entry["profileId"] != "wechat" || entry["outcome"] != "deleted" {
		t.Fatalf("compensation entry = %+v", entry)
	}
	if _, ok := fake.apps["wechat"]; ok {
		t.Fatalf("created profile was not deleted on compensation")
	}
	if len(fake.deletes) != 1 || fake.deletes[0] != "wechat" {
		t.Fatalf("deletes = %v", fake.deletes)
	}
}

func TestConfigureCUDoesNotOverwriteConcurrentProfileDrift(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	fake.defaultP = deskcu.Profile{Observe: []string{"pixel"}, Act: []string{"desk_input"}, Version: 5}
	fake.failOn["browser"] = &deskcu.APIError{Code: "permission_denied", Status: 403, Message: "scope missing"}
	// After configure_cu writes the default profile, a concurrent user edits it.
	fake.afterPut = func(f *fakeDesk) {
		f.defaultP.Observe = []string{"cdp"}
		f.defaultP.Act = []string{"desk_input", "desk_macro"}
		f.defaultP.Version = 99
		f.defaultP.UpdatedBy = "user:owner"
	}
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","runId":"run-drift","deskProfiles":["default","browser"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	compensation, _ := problem["compensation"].([]any)
	if len(compensation) != 1 {
		t.Fatalf("compensation = %+v", compensation)
	}
	entry, _ := compensation[0].(map[string]any)
	if entry["outcome"] != "drift" {
		t.Fatalf("outcome = %v, want drift", entry["outcome"])
	}
	if !containsString(fake.defaultP.Observe, "cdp") || fake.defaultP.Version != 99 {
		t.Fatalf("concurrent edit was overwritten: %+v", fake.defaultP)
	}
}

func TestConfigureCUAuditHasBeforeAfterActorAndNoSecrets(t *testing.T) {
	backend, ctx, tenant, fake, document := configureCUWithFake(t,
		`{"action":"configure_cu","runId":"run-audit"}`)
	if document["error"] != nil {
		t.Fatalf("configure_cu failed: %+v", document)
	}
	_ = fake
	events := configurationEvents(t, backend, ctx, tenant)
	if len(events) == 0 {
		t.Fatal("no configuration.changed audit events")
	}
	for _, event := range events {
		if event.Detail["actor_bot"] != ownerBotID {
			t.Fatalf("audit actor = %v", event.Detail["actor_bot"])
		}
		if event.Detail["run_id"] != "run-audit" {
			t.Fatalf("audit run_id = %v", event.Detail["run_id"])
		}
		raw, _ := json.Marshal(event.Detail)
		lower := strings.ToLower(string(raw))
		for _, forbidden := range []string{"token", "authorization", "bearer", "dcu-"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("audit detail leaked %q: %s", forbidden, raw)
			}
		}
	}
	written := false
	for _, event := range events {
		if event.Detail["step"] == "desk.profile.default" && event.Detail["before"] != nil && event.Detail["after"] != nil {
			written = true
		}
	}
	if !written {
		t.Fatalf("desk write audit lacks before/after: %+v", events)
	}
}

func TestConfigureCUWithoutRealTextModelWritesNothing(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	setOwnerBotDefaultModelForTest(t, backend, ctx, tenant, botteam.ModelRef{ProviderID: "fake", ModelID: "fake"})
	fake := newFakeDesk()
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["status"] != "real_text_model_required" {
		t.Fatalf("status = %v", problem["status"])
	}
	if len(fake.puts) != 0 {
		t.Fatalf("placeholder run wrote Desk: %v", fake.puts)
	}
	if _, err := backend.store.GetTeamBot(ctx, tenant, cuDefaultTeamBotID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("placeholder run wrote Keel: %v", err)
	}
}

func TestConfigureCURejectsInvalidDeskProfileID(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return cuFixtureModelViews() })
	fake := newFakeDesk()
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","deskProfiles":["history"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v", problem["code"])
	}
}

// --- helpers --------------------------------------------------------------

func assertConfigurationAudit(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID) {
	t.Helper()
	events := configurationEvents(t, backend, ctx, tenant)
	if len(events) == 0 {
		t.Fatal("no configuration.changed events")
	}
	hasKeel, hasDesk := false, false
	for _, event := range events {
		switch {
		case strings.HasPrefix(event.Detail["step"].(string), "keel."):
			hasKeel = true
		case strings.HasPrefix(event.Detail["step"].(string), "desk.profile."):
			hasDesk = true
		}
	}
	if !hasKeel || !hasDesk {
		t.Fatalf("audit missing keel=%v desk=%v: %+v", hasKeel, hasDesk, events)
	}
}

func configurationEvents(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID) []store.AuthEvent {
	t.Helper()
	events, err := backend.store.ListAuthEvents(ctx, tenant, store.AuthEventFilter{
		Kind: store.AuthEventConfigurationChanged,
	}, 200)
	if err != nil {
		t.Fatal(err)
	}
	// ListAuthEvents is newest first; the assertions reason chronologically.
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}
	return events
}

func assertAuditOrder(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID, first, second string) {
	t.Helper()
	events := configurationEvents(t, backend, ctx, tenant)
	firstIndex, secondIndex := -1, -1
	for index, event := range events {
		step, _ := event.Detail["step"].(string)
		if step == first && firstIndex < 0 {
			firstIndex = index
		}
		if step == second && secondIndex < 0 && event.Detail["outcome"] == "rolled_back" {
			secondIndex = index
		}
	}
	if firstIndex < 0 || secondIndex < 0 {
		t.Fatalf("audit steps missing: %s=%d %s=%d (%+v)", first, firstIndex, second, secondIndex, events)
	}
	if firstIndex > secondIndex {
		steps := make([]string, 0, len(events))
		for _, event := range events {
			steps = append(steps, fmt.Sprint(event.Detail["step"], "/", event.Detail["outcome"]))
		}
		t.Fatalf("%s recorded after %s; compensation order is wrong: %v", first, second, steps)
	}
}
