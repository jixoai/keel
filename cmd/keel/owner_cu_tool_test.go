package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// updateOwnerBotForTest rewrites the seeded Owner Bot row while preserving the
// identity facts the tools do not own. The callback mutates the record in
// place.
func updateOwnerBotForTest(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID, mutate func(*store.BotRecord)) {
	t.Helper()
	record, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatalf("read owner bot: %v", err)
	}
	mutate(&record)
	if _, err := backend.store.UpdateBot(ctx, record, false); err != nil {
		t.Fatalf("update owner bot: %v", err)
	}
}

func setOwnerBotDefaultModelForTest(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID, model botteam.ModelRef) {
	t.Helper()
	encoded, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	updateOwnerBotForTest(t, backend, ctx, tenant, func(record *store.BotRecord) {
		record.DefaultModel = encoded
	})
}

func setOwnerHarnessPermissionForTest(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID, key string, include bool) {
	t.Helper()
	record, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(record.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	kept := harness.Context.Permissions[:0]
	for _, permission := range harness.Context.Permissions {
		if permission == key {
			continue
		}
		kept = append(kept, permission)
	}
	harness.Context.Permissions = kept
	if include {
		harness.Context.Permissions = append(harness.Context.Permissions, key)
	}
	encoded, err := json.Marshal(harness)
	if err != nil {
		t.Fatal(err)
	}
	updateOwnerBotForTest(t, backend, ctx, tenant, func(updated *store.BotRecord) {
		updated.Harness = encoded
	})
}

func TestOwnerToolConfigureCURequiresPermissionBeforeAnythingElse(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	setOwnerHarnessPermissionForTest(t, backend, ctx, tenant, access.KeyCUConfigure, false)

	// Malformed arguments must not be decoded before the authority check: the
	// caller learns only that it lacks the key.
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","expectedRevision":-1}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("configure_cu without cu.configure was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["permission"] != access.KeyCUConfigure {
		t.Fatalf("permission = %v, want %s", problem["permission"], access.KeyCUConfigure)
	}
	if hint := ownerString(t, problem, "hint"); !strings.Contains(hint, access.KeyCUConfigure) {
		t.Fatalf("hint does not name %s: %s", access.KeyCUConfigure, hint)
	}
}

func TestOwnerToolConfigureCURejectsInvalidArguments(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","expectedRevision":-1}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("negative expectedRevision was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	if message := ownerString(t, problem, "message"); !strings.Contains(message, "expectedRevision") {
		t.Fatalf("message does not name expectedRevision: %q", message)
	}

	result, err = backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("malformed JSON was accepted")
	}
	problem = decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("malformed JSON code = %v, want invalid_arguments", problem["code"])
	}
}

func TestOwnerToolConfigureCUPlaceholderIsReadableAndWritesNothing(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	placeholder := botteam.ModelRef{ProviderID: "fake", ModelID: "fake"}
	setOwnerBotDefaultModelForTest(t, backend, ctx, tenant, placeholder)
	before, err := backend.store.ListBots(ctx, tenant, false, 100)
	if err != nil {
		t.Fatal(err)
	}

	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","idempotencyKey":"cu-init-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("the zero-config placeholder executed CU initialization")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeNotImplemented {
		t.Fatalf("code = %v, want not_implemented", problem["code"])
	}
	if problem["status"] != "real_text_model_required" {
		t.Fatalf("status = %v, want real_text_model_required", problem["status"])
	}
	if message := ownerString(t, problem, "message"); !containsAll(message, "fake/fake", "real text model") {
		t.Fatalf("message is not a readable placeholder refusal: %q", message)
	}
	if hint := ownerString(t, problem, "hint"); !containsAll(hint, "real text model", "No Keel or Desk configuration was written") {
		t.Fatalf("hint is not readable: %q", hint)
	}
	after, err := backend.store.ListBots(ctx, tenant, false, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("placeholder refusal wrote bots: before=%d after=%d", len(before), len(after))
	}
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var stored botteam.ModelRef
	if err := json.Unmarshal(owner.DefaultModel, &stored); err != nil {
		t.Fatal(err)
	}
	if stored != placeholder {
		t.Fatalf("placeholder refusal changed the default model: %+v", stored)
	}
}

func TestOwnerToolConfigureCURequiresLLMTextBaseline(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return ownerDemoModelViews() })

	// A non-text Bot kind is refused before the model catalog is consulted.
	updateOwnerBotForTest(t, backend, ctx, tenant, func(record *store.BotRecord) {
		record.ModelKind = "realtime"
	})
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if result.IsError == nil || !*result.IsError || problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("realtime baseline was accepted: %+v", result.StructuredContent)
	}
	if message := ownerString(t, problem, "message"); !containsAll(message, "text model", "realtime") {
		t.Fatalf("message does not name the text baseline: %q", message)
	}

	// A text Bot whose default model is a non-llm family is refused.
	setOwnerBotDefaultModelForTest(t, backend, ctx, tenant,
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelDecision})
	updateOwnerBotForTest(t, backend, ctx, tenant, func(record *store.BotRecord) {
		record.ModelKind = string(botteam.ModelKindText)
	})
	result, err = backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	problem = decodeOwnerError(t, result.StructuredContent)
	if result.IsError == nil || !*result.IsError || problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("decision-family baseline was accepted: %+v", result.StructuredContent)
	}
	if problem["status"] != "real_text_model_required" {
		t.Fatalf("status = %v, want real_text_model_required", problem["status"])
	}
	if message := ownerString(t, problem, "message"); !containsAll(message, "provider family", modelcfg.ProviderTypeLLM) {
		t.Fatalf("message does not name the llm family: %q", message)
	}

	// The valid text/llm baseline passes validation and then runs the real
	// Keel+Desk engine against the test's in-memory Desk.
	setOwnerBotDefaultModelForTest(t, backend, ctx, tenant,
		botteam.ModelRef{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM})
	fake := newFakeDesk()
	backend.deskFactory = func(context.Context) (deskcu.Client, error) { return fake, nil }
	result, err = backend.Invoke(ctx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","idempotencyKey":"cu-init-2","expectedRevision":0}`))
	if err != nil {
		t.Fatal(err)
	}
	document := ownerResultDocument(t, result)
	if document["error"] != nil {
		t.Fatalf("valid baseline did not initialize: %+v", document)
	}
	if document["runId"] != "cu-init-2" {
		t.Fatalf("runId = %v, want the idempotency key", document["runId"])
	}
}

func TestOwnerToolConfigureCUWithoutModelCatalogIsNotWired(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	// The fixture's model is complete but no live projection is wired, so the
	// baseline cannot be verified.
	result, err := backend.Invoke(ctx, toolsurface.ActionConfigureCU, json.RawMessage(`{"action":"configure_cu"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("configure_cu succeeded without a model catalog")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeNotWired {
		t.Fatalf("code = %v, want not_wired", problem["code"])
	}
	if problem["status"] != "model_catalog_unavailable" {
		t.Fatalf("status = %v, want model_catalog_unavailable", problem["status"])
	}
}

func TestOwnerToolConfigureCUIsReservedForOwnerBot(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	workerID := createBotForTest(t, backend, ctx,
		`{"name":"Worker","botId":"worker","tools":["read"],"permissions":["file.read","cu.configure"]}`)
	worker, err := backend.store.GetBot(ctx, tenant, workerID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, worker.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := backend.store.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: workerID,
		AccountID: profile.AccountID, CreatedByAccountID: profile.AccountID,
	}); err != nil {
		t.Fatal(err)
	}
	workerCtx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: tenant.String(), SessionID: sessionID.String(),
	})
	result, err := backend.Invoke(workerCtx, toolsurface.ActionConfigureCU,
		json.RawMessage(`{"action":"configure_cu","idempotencyKey":"cu-init-worker","expectedRevision":0}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("configure_cu ran as a non-Owner Bot")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if message := ownerString(t, problem, "message"); !strings.Contains(message, ownerBotID) {
		t.Fatalf("message does not name the Owner Bot: %q", message)
	}
	if hint := ownerString(t, problem, "hint"); !strings.Contains(hint, "Owner Bot") ||
		strings.Contains(hint, "ask a tenant owner to grant cu.configure") {
		t.Fatalf("hint misdirects the caller: %q", hint)
	}
}

func TestOwnerToolCanAssignCUToolToWorkerButNotOwnerBot(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setServedTools([]string{"bash", "read", "write", "edit", "owner", "keel_computer-use_computer_use", "vision_ground"})
	// A worker (future Captain/member) may be configured with a CU tool or the
	// screen-reading vision grounding tool: the owner tool validates against the
	// full served tool set, not the filtered Owner Bot Harness.
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Captain","botId":"captain","tools":["read","keel_computer-use_computer_use","vision_ground"],"permissions":["file.read","plugin.invoke","vision.ground"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_bot could not assign a CU tool to a worker: %+v", result.StructuredContent)
	}
	// The seeded Owner Bot cannot grant itself CU execution tools through
	// update_bot between reconciles.
	ownerBefore, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	refused, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"owner","tools":["read","keel_computer-use_computer_use"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatalf("update_bot gave the seeded Owner Bot a CU tool: %+v", refused.StructuredContent)
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	if message := ownerString(t, problem, "message"); !containsAll(message, "Owner Bot", "keel_computer-use_computer_use") {
		t.Fatalf("message does not explain the Owner Bot CU restriction: %q", message)
	}
	ownerAfter, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	if string(ownerAfter.Harness) != string(ownerBefore.Harness) {
		t.Fatalf("refused update changed the Owner Bot harness")
	}
	// The same guard covers the screen-reading vision grounding tool: the
	// Owner Bot configures the workspace and never observes the screen, even
	// when a vision provider is configured.
	refusedVision, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"owner","tools":["read","vision_ground"],"permissions":["file.read","vision.ground"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if refusedVision.IsError == nil || !*refusedVision.IsError {
		t.Fatalf("update_bot gave the seeded Owner Bot vision_ground: %+v", refusedVision.StructuredContent)
	}
	visionProblem := decodeOwnerError(t, refusedVision.StructuredContent)
	if visionProblem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("vision code = %v, want invalid_arguments", visionProblem["code"])
	}
	if message := ownerString(t, visionProblem, "message"); !containsAll(message, "Owner Bot", "vision_ground") {
		t.Fatalf("message does not explain the Owner Bot screen-observation restriction: %q", message)
	}
	ownerFinal, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	if string(ownerFinal.Harness) != string(ownerBefore.Harness) {
		t.Fatalf("refused vision update changed the Owner Bot harness")
	}
}
